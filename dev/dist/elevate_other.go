//go:build !windows

package main

import "errors"

// runElevated gives an error: the UAC prompt is a part of Windows.
func runElevated(string, string) (uint32, error) {
	return 0, errors.New("-install is available only on Windows")
}
