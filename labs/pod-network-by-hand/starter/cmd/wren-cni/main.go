// Command wren-cni implements a Linux CNI v1.0.0 bridge network plugin.
package main

import (
	"fmt"
	"io"
	"os"
)

func run(stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdin
	_ = stdout
	_, _ = fmt.Fprintln(stderr, "wren-cni: not implemented yet (see labs/pod-network-by-hand/README.md)")
	return 1
}

func main() {
	os.Exit(run(os.Stdin, os.Stdout, os.Stderr))
}
