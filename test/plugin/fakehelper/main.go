// Command fakehelper stands in for `datumctl auth get-token`, the credentials
// helper the plugin runs through DATUM_CREDENTIALS_HELPER. It is a Go program
// rather than a shell script so the harness runs the same way on Windows.
//
// It prints the token in FAKEHELPER_TOKEN and appends its arguments to the file
// named by FAKEHELPER_LOG, so a test can prove the plugin invoked it with the
// documented shape.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if path := os.Getenv("FAKEHELPER_LOG"); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
			_ = f.Close()
		}
	}
	if len(os.Args) >= 3 && os.Args[1] == "auth" && os.Args[2] == "get-token" {
		fmt.Println(os.Getenv("FAKEHELPER_TOKEN"))
		return
	}
	fmt.Fprintln(os.Stderr, "fakehelper: unexpected arguments:", strings.Join(os.Args[1:], " "))
	os.Exit(1)
}
