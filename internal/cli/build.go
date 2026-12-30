package cli

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/Keller-EC/HyperVHound/internal/graph"
	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/output"
)

func newBuildCommand() *cobra.Command {
	var rawDir, outputDir string
	cmd := &cobra.Command{
		Use:     "build --from-raw DIR",
		Short:   "Build the BloodHound files from saved snapshots",
		Example: "  hypervhound build --from-raw out/raw -o out",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if rawDir == "" {
				return errors.New("no snapshots: use --from-raw")
			}
			snapshots, err := output.ReadSnapshots(rawDir)
			if err != nil {
				return err
			}
			_, err = writeGraph(cmd.OutOrStdout(), cmd.ErrOrStderr(), outputDir, snapshots)
			return err
		},
	}
	cmd.Flags().StringVar(&rawDir, "from-raw", "", "directory with snapshots made by collect --save-raw")
	cmd.Flags().StringVarP(&outputDir, "output", "o", "out", "output directory")
	return cmd
}

func newSchemaCommand() *cobra.Command {
	var outputDir string
	cmd := &cobra.Command{
		Use:   "schema",
		Short: "Write the BloodHound extension that defines the Hyper-V nodes",
		Long: `Write the BloodHound extension that defines the Hyper-V nodes.

Install it in BloodHound before uploading data. Without it the nodes are
visible, but pathfinding does not use them. Needs BloodHound 9.9.0 or newer.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := output.WriteSchema(outputDir)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "saved", path)
			return err
		},
	}
	cmd.Flags().StringVarP(&outputDir, "output", "o", "out", "output directory")
	return cmd
}

// writeGraph saves the graph and returns the warnings that it printed.
func writeGraph(out, warnings io.Writer, dir string, snapshots []model.Snapshot) ([]string, error) {
	result := graph.Build(snapshots)
	for _, w := range result.Warnings {
		_, _ = fmt.Fprintln(warnings, "warning:", w)
	}
	if len(result.HyperV.Graph.Nodes) == 0 {
		return nil, errors.New("nothing to put into the graph")
	}
	paths, err := output.WriteGraph(dir, result, time.Now())
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		if _, err := fmt.Fprintln(out, "saved", path); err != nil {
			return nil, err
		}
	}
	return result.Warnings, nil
}
