// Command penciled is a self-hosted scheduling and booking server and CLI.
package main

import (
	"os"

	// Embed the IANA time-zone database so zones work on hosts and container
	// images without one.
	_ "time/tzdata"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
