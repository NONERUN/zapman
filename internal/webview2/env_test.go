package webview2

import (
	"os"
	"testing"
)

func TestClearEnv(t *testing.T) {
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--remote-debugging-port=9222")
	t.Setenv("WebView2_Browser_Executable_Folder", `C:\x`)
	t.Setenv("ZAPMAN_WEBVIEW2_KEEP", "1")
	if err := ClearEnv(); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "WebView2_Browser_Executable_Folder"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Errorf("%s = %q, want no variable", k, v)
		}
	}
	if os.Getenv("ZAPMAN_WEBVIEW2_KEEP") != "1" {
		t.Error("ZAPMAN_WEBVIEW2_KEEP is removed")
	}
}
