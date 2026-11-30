// Command manifest writes the manifest manifest-<version>.json of a release
// folder (see internal/update). The Release workflow runs it on the folder
// of the bundle, before the archives; dev/dist writes the same manifest.
//
//	go run ./dev/manifest -dir <folder> -version <tag>
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/NONERUN/zapman/internal/update"
)

func main() {
	dir := flag.String("dir", "", "the release folder")
	version := flag.String("version", "", "the tag of the release, for example v0.2.0")
	flag.Parse()
	if err := run(*dir, *version); err != nil {
		fmt.Fprintln(os.Stderr, "manifest:", err)
		os.Exit(1)
	}
}

func run(dir, version string) error {
	if dir == "" || version == "" {
		return errors.New("use -dir <folder> -version <tag>")
	}
	m, err := update.Make(dir, version)
	if err != nil {
		return err
	}
	if err := m.Write(dir); err != nil {
		return err
	}
	fmt.Printf("%s: %d files\n", version, len(m.Files))
	return nil
}
