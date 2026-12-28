// Command wren-health checks the health of Ledger's Kubernetes fleet.
package main

import (
	"fmt"
	"io"
	"os"
)

func run(args []string, stdout, stderr io.Writer) int {
	_ = args
	_ = stdout
	_, _ = fmt.Fprintln(stderr, "wren-health: not implemented yet (see labs/fleet-health/README.md)")
	return 1
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
