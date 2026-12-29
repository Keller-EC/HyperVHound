// Command hypervhound collects Hyper-V data for BloodHound.
package main

import (
	"fmt"
	"os"

	"github.com/Keller-EC/HyperVHound/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	if err := cli.NewRootCommand(version).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
