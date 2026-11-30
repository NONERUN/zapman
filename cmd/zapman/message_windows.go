package main

import "golang.org/x/sys/windows"

// showMessage shows a message box without an owner window.
func showMessage(title, text string, isErr bool) {
	t, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	s, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	flags := uint32(windows.MB_OK | windows.MB_ICONINFORMATION | windows.MB_SETFOREGROUND)
	if isErr {
		flags = windows.MB_OK | windows.MB_ICONERROR | windows.MB_SETFOREGROUND
	}
	_, _ = windows.MessageBox(0, s, t, flags)
}
