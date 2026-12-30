// Package cli defines the hypervhound commands and flags.
package cli

import "github.com/spf13/cobra"

// NewRootCommand returns the hypervhound command with all subcommands attached.
func NewRootCommand(version string) *cobra.Command {
	root := &cobra.Command{
		Use:   "hypervhound",
		Short: "Collect Hyper-V hosts and virtual machines for BloodHound",
		// main prints the error once, without the usage text.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.AddCommand(newCollectCommand(version), newBuildCommand(), newSchemaCommand(), newVersionCommand(version))
	return root
}
