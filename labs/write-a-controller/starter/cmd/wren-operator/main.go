// Command wren-operator reconciles Ledger ServiceConfig custom resources.
package main

import (
	"fmt"
	"io"
	"os"
)

func run(args []string, stdout, stderr io.Writer) int {
	_ = args
	_ = stdout
	_, _ = fmt.Fprintln(stderr, "wren-operator: not implemented yet (see labs/write-a-controller/README.md)")
	return 1
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
