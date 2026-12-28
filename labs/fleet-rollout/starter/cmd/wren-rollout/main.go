// Command wren-rollout rolls out workloads across Ledger's Kubernetes fleet in waves.
package main

import (
	"fmt"
	"io"
	"os"
)

func run(args []string, stdout, stderr io.Writer) int {
	_ = args
	_ = stdout
	_, _ = fmt.Fprintln(stderr, "wren-rollout: not implemented yet (see labs/fleet-rollout/README.md)")
	return 1
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
