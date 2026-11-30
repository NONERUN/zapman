package main

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The flags of SHELLEXECUTEINFOW.fMask.
const (
	seeMaskNoCloseProcess = 0x00000040 // SEE_MASK_NOCLOSEPROCESS: give hProcess
	seeMaskNoAsync        = 0x00000100 // SEE_MASK_NOASYNC: return after the start
	seeMaskFlagNoUI       = 0x00000400 // SEE_MASK_FLAG_NO_UI: no message box on an error
)

// shellExecuteInfo is SHELLEXECUTEINFOW of shellapi.h. The Go types have the
// size and the alignment of the C types, so the layout is the same. On amd64
// the size is 112 bytes (TestShellExecuteInfoSize).
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.HWND
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle // the union of hIcon and hMonitor
	hProcess     windows.Handle
}

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// runElevated starts file with the command line params with administrator
// rights (verb runas, UAC prompt) and waits for the process. It gives the
// exit code of the process. It waits only for this process, not for its
// child processes.
func runElevated(file, params string) (uint32, error) {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return 0, err
	}
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return 0, err
	}
	p, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return 0, err
	}

	// ShellExecuteEx can use COM. Microsoft tells to initialize COM on the
	// thread before the call.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || errors.Is(err, windows.Errno(1)) { // 1: S_FALSE, COM is already initialized.
		defer windows.CoUninitialize()
	}

	info := shellExecuteInfo{
		fMask:        seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI,
		lpVerb:       verb,
		lpFile:       f,
		lpParameters: p,
		nShow:        windows.SW_HIDE,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info))) //nolint:gosec // G103: the API takes a pointer to SHELLEXECUTEINFOW.
	if r == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, errCancelled
		}
		return 0, fmt.Errorf("ShellExecuteEx %s: %w", file, err)
	}
	if info.hProcess == 0 {
		return 0, fmt.Errorf("ShellExecuteEx %s: no process handle", file)
	}
	defer windows.CloseHandle(info.hProcess) //nolint:errcheck // wait-only handle.

	if _, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE); err != nil {
		return 0, fmt.Errorf("wait for %s: %w", file, err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &code); err != nil {
		return 0, fmt.Errorf("exit code of %s: %w", file, err)
	}
	return code, nil
}
