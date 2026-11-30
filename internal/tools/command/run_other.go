//go:build !windows

package command

import (
	"context"
	"errors"
)

// ErrNotWindows is the error of Run on other systems.
var ErrNotWindows = errors.New("the tools work only on Windows")

// SystemDir gives the usual system folder of Windows. On other systems
// it is only a path for the tests.
func SystemDir() string { return `C:\Windows\System32` }

// Run gives ErrNotWindows: the tools run the programs of Windows.
func Run(context.Context, string, ...string) (Result, error) {
	return Result{}, ErrNotWindows
}
