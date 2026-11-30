//go:build !windows

package logips

// FindExe gives "": the games run only on Windows.
func FindExe(string) (string, error) { return "", nil }
