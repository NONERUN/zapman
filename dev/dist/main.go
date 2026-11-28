// Command dist makes the folder of the release archive on the local
// computer, so that you can see what the archive will have.
//
// It does the steps of the Release workflow (.github/workflows/release.yml)
// on the committed files of a git ref, not on the working tree:
//
//  1. git archive of the ref into a temporary folder;
//  2. for a tag vMAJOR.MINOR.PATCH, the version info of the exe (go-winres);
//     for an other tag the committed .syso (0.0.0.0) stays;
//  3. go build with the flags of the workflow and app.Version = the tag;
//  4. the files of the bundle into <out>/zapman-<tag>/, without docs/dev.md and docs/flowseal/;
//  5. the manifest manifest-<tag>.json of the files (internal/update), as
//     "Write the manifest" of the workflow;
//  6. with -zip, also <out>/zapman-<tag>.zip;
//  7. with -install <folder>, the update of the zapman folder to the bundle
//     with administrator rights (UAC): the copy of the bundle into
//     <folder>\.update\zapman-<tag>, then its zapman.exe -install-to
//     <folder> (see install). This is the update of a release, so a folder
//     that you use every day can follow your commits.
//
// The workflow also runs go test and makes the .rar and the .tar.gz. This
// tool does not. When you change the bundle in the workflow, change
// bundleFiles and bundleDirs here.
//
// Run it in the root of the repository:
//
//	go run ./dev/dist [-ref HEAD] [-tag v0.0.0-dist.<hash>] [-out .local/dist] [-zip] [-install <folder>]
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/NONERUN/zapman/internal/update"
)

// The files and folders of the bundle, as in "Prepare release bundle" of the
// workflow. bundleDrop is removed from the bundle after the copy.
var (
	bundleFiles = []string{"README.md", "LICENSE.txt", "CHANGELOG.md", "assets/app.LICENSE.txt"}
	bundleDirs  = []string{"bin", "lists", "strategies", "docs"}
	bundleDrop  = []string{"docs/dev.md", "docs/flowseal"}
)

// releaseTag is the tag format of the workflow.
var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// options are the command line options.
type options struct {
	Ref string // git ref of the source
	Tag string // the version; empty: v0.0.0-dist.<short hash of Ref>
	Out string // folder of the bundle
	Zip bool   // also make the zip
	// Install is the zapman folder to update to the bundle; empty: no update.
	Install string
}

func main() {
	var o options
	flag.StringVar(&o.Ref, "ref", "HEAD", "git ref of the source")
	flag.StringVar(&o.Tag, "tag", "", "the version (default: v0.0.0-dist.<short hash of the ref>)")
	flag.StringVar(&o.Out, "out", filepath.Join(".local", "dist"), "folder of the bundle")
	flag.BoolVar(&o.Zip, "zip", false, "also make zapman-<tag>.zip")
	flag.StringVar(&o.Install, "install", "", "update this zapman folder to the bundle (UAC prompt)")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "dist:", err)
		os.Exit(1)
	}
}

func run(o options) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return errors.New("run the tool in the root of the repository")
	}
	hash, err := output("git", "rev-parse", "--short", o.Ref+"^{commit}")
	if err != nil {
		return err
	}
	if o.Tag == "" {
		o.Tag = "v0.0.0-dist." + hash
	}
	if strings.ContainsAny(o.Tag, `/\:`) {
		return fmt.Errorf("tag %q: a tag is a part of a file name", o.Tag)
	}

	tmp, err := os.MkdirTemp("", "zapman-dist-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) //nolint:errcheck // a temporary folder.
	src := filepath.Join(tmp, "src")
	if err := archive(o.Ref, src); err != nil {
		return err
	}

	if releaseTag.MatchString(o.Tag) {
		v := strings.TrimPrefix(o.Tag, "v")
		err := command(filepath.Join(src, "cmd", "zapman"), "go", "tool", "-modfile=../../tools/go.mod",
			"go-winres", "make", "--in", "winres.json", "--arch", "amd64", "--out", "rsrc",
			"--file-version", v, "--product-version", v)
		if err != nil {
			return err
		}
	}

	out, err := filepath.Abs(o.Out)
	if err != nil {
		return err
	}
	name := "zapman-" + o.Tag
	dst := filepath.Join(out, name)
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	exe := filepath.Join(dst, "zapman.exe")
	err = command(src, "go", "build", "-tags", "production", "-trimpath",
		"-ldflags", "-s -w -H windowsgui -X github.com/NONERUN/zapman/internal/app.Version="+o.Tag,
		"-o", exe, "./cmd/zapman")
	if err != nil {
		return err
	}

	for _, f := range bundleFiles {
		if err := copyFile(filepath.Join(src, filepath.FromSlash(f)), filepath.Join(dst, filepath.FromSlash(f))); err != nil {
			return err
		}
	}
	for _, d := range bundleDirs {
		if err := copyDir(filepath.Join(src, d), filepath.Join(dst, d)); err != nil {
			return err
		}
	}
	for _, f := range bundleDrop {
		// RemoveAll: docs/flowseal is a folder, and an older -ref may not
		// have it.
		if err := os.RemoveAll(filepath.Join(dst, filepath.FromSlash(f))); err != nil {
			return err
		}
	}

	m, err := update.Make(dst, o.Tag)
	if err != nil {
		return err
	}
	if err := m.Write(dst); err != nil {
		return err
	}

	sum, err := sha256File(exe)
	if err != nil {
		return err
	}
	fmt.Printf("%s  %s\n", sum, exe)
	if o.Zip {
		z := dst + ".zip"
		if err := zipDir(dst, name, z); err != nil {
			return err
		}
		if sum, err = sha256File(z); err != nil {
			return err
		}
		fmt.Printf("%s  %s\n", sum, z)
	}
	fmt.Println(dst)
	if o.Install != "" {
		return install(dst, o.Install, o.Tag)
	}
	return nil
}

// The exit codes of the elevated script before the installer runs. The
// installer (zapman.exe -install-to) gives 0 or 1.
const (
	exitCopy = 2 // the copy into DownloadDir failed
	exitHash = 3 // the copy in DownloadDir is not the bundle
)

// errCancelled is the error of runElevated when the user cancels the UAC
// prompt.
var errCancelled = errors.New("the UAC prompt was cancelled")

// install updates the zapman folder dir to the bundle in the folder bundle
// (the version tag) with administrator rights. The tool starts Windows
// PowerShell with the rights through ShellExecuteEx (runElevated, UAC
// prompt) and waits for it. That PowerShell does the steps of the GUI update
// (internal/app/selfupdate.go):
//
//  1. it removes dir\DownloadDir and copies the bundle into
//     dir\DownloadDir\ReleaseDir(tag). The rights of dir apply there, so a
//     process without administrator rights cannot change the exe before it
//     runs. The temporary folder of the user does not give this. The copy
//     needs the rights when dir is, for example, in Program Files;
//  2. it compares the SHA256 of the copied zapman.exe and manifest with the
//     files of the bundle. The installer compares the other files with the
//     manifest;
//  3. it runs the copied zapman.exe -install-to dir and waits for it.
//
// Do not use Start-Process -Wait in the script: it also waits for the child
// processes, and the installer starts the new zapman.exe. WaitForExit waits
// only for the installer.
func install(bundle, dir, tag string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	// Find a wrong folder before the UAC prompt. A missing folder is a new
	// zapman folder: the elevated script makes it.
	if _, err := os.Stat(dir); err == nil {
		if err := update.CheckRoot(dir); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	script, err := elevatedScript(bundle, dir, tag)
	if err != nil {
		return err
	}
	code, err := runElevated(powershell(), elevatedParams(script))
	if err != nil {
		return fmt.Errorf("update %s: %w", dir, err)
	}
	switch code {
	case 0:
		fmt.Println("updated", dir)
		return nil
	case exitCopy:
		return fmt.Errorf("update %s: the copy of the bundle into %s failed", dir, filepath.Join(dir, update.DownloadDir))
	case exitHash:
		return fmt.Errorf("update %s: the copy in %s is not the bundle (SHA256)", dir, filepath.Join(dir, update.DownloadDir))
	}
	return fmt.Errorf("update %s: exit code %d (the message box of zapman has the error)", dir, code)
}

// elevatedParams gives the command line of Windows PowerShell for the
// elevated script. The base64 has no spaces and no quotes, thus the
// parameters need no quotes.
func elevatedParams(script string) string {
	return "-NoProfile -NonInteractive -WindowStyle Hidden -EncodedCommand " + encodeCommand(script)
}

// elevatedScript gives the PowerShell script of install for the bundle in
// the folder bundle (the version tag) and the zapman folder dir.
func elevatedScript(bundle, dir, tag string) (string, error) {
	manifest, err := update.ManifestName(tag)
	if err != nil {
		return "", err
	}
	sums := make([]string, 0, 2)
	for _, f := range []string{update.ExeName, manifest} {
		sum, err := update.FileSHA256(filepath.Join(bundle, f))
		if err != nil {
			return "", err
		}
		sums = append(sums, "@("+psQuote(f)+","+psQuote(sum)+")")
	}
	// [IO.Directory]::Delete does not go into a link (junction). An other
	// process could put a link to a system folder in DownloadDir when dir
	// is writable for it. Remove-Item of Windows PowerShell 5.1 can delete
	// the files of the link target. The SHA256 also comes from .NET, not
	// from Get-FileHash (Microsoft.PowerShell.Utility): a wrong PSModulePath
	// can stop the load of the module. The elevated process does not get the
	// environment of the tool (the Application Information service starts
	// it), but it gets the PSModulePath of the user, if the user set one.
	// The tests run the script without UAC, with the environment of go test;
	// when go test runs in pwsh, PSModulePath has the modules of pwsh.
	s := `$ErrorActionPreference = 'Stop'
$root = ` + psQuote(dir) + `
$up = Join-Path $root ` + psQuote(update.DownloadDir) + `
$dst = Join-Path $up ` + psQuote(update.ReleaseDir(tag)) + `
try {
	[void][IO.Directory]::CreateDirectory($root)
	if (Test-Path -LiteralPath $up) {
		$i = Get-Item -LiteralPath $up -Force
		if ($i.Attributes -band [IO.FileAttributes]::ReparsePoint) { [IO.Directory]::Delete($up) } else { [IO.Directory]::Delete($up, $true) }
	}
	[void][IO.Directory]::CreateDirectory($up)
	Copy-Item -LiteralPath ` + psQuote(bundle) + ` -Destination $dst -Recurse -Force
} catch { [Console]::Error.WriteLine($_); exit ` + fmt.Sprint(exitCopy) + ` }
try {
	foreach ($f in @(` + strings.Join(sums, ",") + `)) {
		$s = [IO.File]::OpenRead((Join-Path $dst $f[0]))
		try { $h = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($s)) -replace '-', '' } finally { $s.Dispose() }
		if ($h -ne $f[1]) { exit ` + fmt.Sprint(exitHash) + ` }
	}
} catch { [Console]::Error.WriteLine($_); exit ` + fmt.Sprint(exitHash) + ` }
$p = Start-Process -FilePath (Join-Path $dst ` + psQuote(update.ExeName) + `) -ArgumentList '-install-to', ` + psQuote(argQuote(dir)) + ` -PassThru
$null = $p.Handle
$p.WaitForExit()
exit $p.ExitCode
`
	return s, nil
}

// argQuote gives the path s as one argument of a Windows command line, in
// double quotes. A \ before the closing quote escapes the quote, thus argQuote
// doubles the \ at the end: D:\ gives "D:\\". A Windows path has no quote.
func argQuote(s string) string {
	t := strings.TrimRight(s, `\`)
	return `"` + t + strings.Repeat(`\`, 2*(len(s)-len(t))) + `"`
}

// psQuote gives s as a PowerShell string in single quotes.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// encodeCommand gives the script for powershell -EncodedCommand: base64 of
// UTF-16LE.
func encodeCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// powershell gives the path of Windows PowerShell in the system folder, so
// that the elevated step does not take an other powershell.exe from PATH.
func powershell() string {
	if r := os.Getenv("SystemRoot"); r != "" {
		return filepath.Join(r, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	return "powershell"
}

// archive writes the files of the git ref to the folder dir.
func archive(ref, dir string) error {
	cmd := exec.Command("git", "archive", "--format=tar", ref)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	r, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	xerr := untar(r, dir)
	_, _ = io.Copy(io.Discard, r)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git archive %s: %w: %s", ref, err, strings.TrimSpace(stderr.String()))
	}
	return xerr
}

// untar writes the regular files and the folders of the tar stream r to dir.
func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.FromSlash(h.Name)) {
			return fmt.Errorf("git archive: bad path %q", h.Name)
		}
		p := filepath.Join(dir, filepath.FromSlash(h.Name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeFile(p, tr); err != nil {
				return err
			}
		}
	}
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		return copyFile(p, filepath.Join(dst, rel))
	})
}

func copyFile(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read-only file.
	return writeFile(dst, f)
}

func writeFile(path string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// zipDir writes the folder dir to the zip file path. The names in the zip
// start with root/, as in the release zip.
func zipDir(dir, root, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		w, err := zw.Create(root + "/" + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		if cerr := in.Close(); err == nil {
			err = cerr
		}
		return err
	})
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only file.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// command runs name with args in the folder dir. The output goes to the
// output of the tool.
func command(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// output runs name with args and gives the output without the line end.
func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(b)), nil
}
