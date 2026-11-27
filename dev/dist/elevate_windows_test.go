package main

import (
	"errors"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// TestShellExecuteInfoSize: cbSize must be the size of SHELLEXECUTEINFOW,
// else ShellExecuteEx fails.
func TestShellExecuteInfoSize(t *testing.T) {
	want := map[string]uintptr{"amd64": 112, "arm64": 112, "386": 60}[runtime.GOARCH]
	if want == 0 {
		t.Skipf("no size for %s", runtime.GOARCH)
	}
	if got := unsafe.Sizeof(shellExecuteInfo{}); got != want {
		t.Errorf("size of shellExecuteInfo = %d, want %d", got, want)
	}
	if got := unsafe.Offsetof(shellExecuteInfo{}.hProcess); got != want-unsafe.Sizeof(uintptr(0)) {
		t.Errorf("offset of hProcess = %d, want the last field", got)
	}
}

// TestElevatedParamsRun: Windows PowerShell takes the command line of
// elevatedParams as ShellExecuteEx gives it (file, space, parameters) and
// gives the exit code of the script. The test runs without UAC.
func TestElevatedParamsRun(t *testing.T) {
	ps := powershell()
	cmd := exec.Command(ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + ps + `" ` + elevatedParams("exit 5")}
	err := cmd.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 5 {
		t.Errorf("run = %v, want exit code 5", err)
	}
}
