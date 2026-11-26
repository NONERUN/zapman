//go:build !windows

package main

import (
	"fmt"
	"os"
)

// showMessage writes the message to stderr: the program is for Windows only.
func showMessage(title, text string, _ bool) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, text)
}
