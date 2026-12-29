// Command hypervhound collects Hyper-V data for BloodHound.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/Keller-EC/HyperVHound/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := cli.NewRootCommand(version).ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(cli.ExitCode(err))
	}
}
