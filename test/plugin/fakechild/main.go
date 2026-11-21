// Command fakechild is the program the harness has the plugin run. It reports
// its own environment so a test can check what actually reached a child, and it
// is a Go program so it behaves the same on Windows as elsewhere.
//
// Each argument is either a variable name, which is printed as NAME=value (or
// NAME=<unset>), or exit=N, which sets the exit status. It always ends by
// printing DATUM_VARS=, the sorted, comma-separated names of every variable
// whose name starts with DATUM_ in any case: a leak the plugin must prevent.
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

func main() {
	code := 0
	for _, arg := range os.Args[1:] {
		if n, ok := strings.CutPrefix(arg, "exit="); ok {
			code, _ = strconv.Atoi(n)
			continue
		}
		if v, ok := os.LookupEnv(arg); ok {
			fmt.Printf("%s=%s\n", arg, v)
		} else {
			fmt.Printf("%s=<unset>\n", arg)
		}
	}
	var leaked []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if len(name) >= 6 && strings.EqualFold(name[:6], "DATUM_") {
			leaked = append(leaked, name)
		}
	}
	sort.Strings(leaked)
	fmt.Printf("DATUM_VARS=%s\n", strings.Join(leaked, ","))
	os.Exit(code)
}
