// Package webview2 keeps the WebView2 browser of the GUI under the control
// of the code.
package webview2

import (
	"os"
	"strings"
)

// envPrefix is the prefix of the environment variables that WebView2 reads
// at start: for example WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS (it can open a
// remote debugging port) and WEBVIEW2_BROWSER_EXECUTABLE_FOLDER (an other
// browser). A user without admin rights can set them in the user
// environment, and zapman runs with admin rights.
const envPrefix = "WEBVIEW2_"

// ClearEnv removes the WebView2 variables from the environment of the
// process. Call it before WebView2 starts. The names on Windows do not have
// case, thus the compare does not use case.
func ClearEnv() error {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if len(k) < len(envPrefix) || !strings.EqualFold(k[:len(envPrefix)], envPrefix) {
			continue
		}
		if err := os.Unsetenv(k); err != nil {
			return err
		}
	}
	return nil
}
