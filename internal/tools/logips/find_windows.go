package logips

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FindExe gives the path of the exe of a process with the exe name name
// (no folder, case does not matter). It gives "" when no such process
// runs or it cannot read the path. It does not need administrator rights.
func FindExe(name string) (string, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(snap) //nolint:errcheck // a close of a snapshot.
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) {
			continue
		}
		exe, err := imagePath(e.ProcessID)
		if err != nil {
			// The process stopped, or it is of an other user.
			continue
		}
		return exe, nil
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return "", err
	}
	return "", nil
}

// imagePath gives the path of the exe of the process.
func imagePath(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h) //nolint:errcheck // a close of a process handle.
	var buf [windows.MAX_LONG_PATH]uint16
	n := uint32(windows.MAX_LONG_PATH)
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}
