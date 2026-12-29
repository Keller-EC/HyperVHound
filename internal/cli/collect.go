package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Keller-EC/HyperVHound/internal/auth"
	"github.com/Keller-EC/HyperVHound/internal/hyperv"
	"github.com/Keller-EC/HyperVHound/internal/localgroup"
	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/output"
	"github.com/Keller-EC/HyperVHound/internal/runner"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

type collectOptions struct {
	target         string
	username       string
	domain         string
	password       string
	outputDir      string
	saveRaw        bool
	connectTimeout time.Duration
	hostTimeout    time.Duration
}

func newCollectCommand(version string) *cobra.Command {
	var opts collectOptions
	cmd := &cobra.Command{
		Use:   "collect -t HOST -u USER",
		Short: "Read the virtual machines of a Hyper-V host and write files for BloodHound",
		Example: `  hypervhound collect -t HV01 -d contoso.local -u collector
  hypervhound collect -t 192.0.2.10 -u 'CONTOSO\collector' --save-raw -o out`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCollect(cmd, opts, version)
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&opts.target, "target", "t", "", "Hyper-V host, name or IP address")
	flags.StringVarP(&opts.username, "username", "u", "", `account, USER with -d, DOMAIN\USER or USER@DOMAIN`)
	flags.StringVarP(&opts.domain, "domain", "d", "", "domain of the account, or the host name for a local one")
	flags.StringVarP(&opts.password, "password", "p", "", "password, visible in the process list; asked for or read from stdin when omitted")
	flags.StringVarP(&opts.outputDir, "output", "o", "out", "output directory")
	flags.BoolVar(&opts.saveRaw, "save-raw", false, "also save the collected data to OUTPUT/raw as JSON for the build command")
	flags.DurationVar(&opts.connectTimeout, "connect-timeout", 5*time.Second, "time to wait for the host to answer")
	flags.DurationVar(&opts.hostTimeout, "host-timeout", 2*time.Minute, "time limit for the whole host")
	return cmd
}

func runCollect(cmd *cobra.Command, opts collectOptions, version string) error {
	if opts.target == "" {
		return errors.New("no target: use -t")
	}
	if strings.ContainsAny(opts.target, ", ") {
		return errors.New("only one target is supported")
	}
	if opts.connectTimeout <= 0 || opts.hostTimeout <= 0 {
		return errors.New("timeouts must be positive")
	}
	// Check the name before asking for the password.
	creds, err := auth.NewCredentials(opts.username, opts.domain, "")
	if err != nil {
		return fmt.Errorf("-u: %w", err)
	}
	creds.Password = auth.Secret(opts.password)
	if !cmd.Flags().Changed("password") {
		creds.Password, err = readPassword(cmd.InOrStdin(), cmd.ErrOrStderr(), creds.Username)
		if err != nil {
			return err
		}
	}

	r := runner.Runner{
		HostTimeout: opts.hostTimeout,
		Dial: func(ctx context.Context, target string) (hyperv.Querier, error) {
			client, err := wmi.Dial(ctx, target, creds, opts.connectTimeout)
			if err != nil {
				// A nil *wmi.Client in the interface would not compare to nil.
				return nil, err
			}
			return client, nil
		},
		Admins: func(ctx context.Context, target string, client hyperv.Querier) ([]model.Principal, error) {
			samr := func(ctx context.Context) ([]model.Principal, error) {
				return localgroup.ReadSAMR(ctx, target, creds, opts.connectTimeout)
			}
			return localgroup.Read(ctx, samr, client)
		},
	}
	host := r.CollectHost(cmd.Context(), opts.target)

	if err := printHost(cmd.OutOrStdout(), host); err != nil {
		return err
	}
	snapshot := model.Snapshot{
		FormatVersion: model.FormatVersion,
		ToolVersion:   version,
		CollectedAt:   time.Now().UTC().Truncate(time.Second),
		Host:          host,
	}
	if opts.saveRaw {
		path, err := output.WriteSnapshot(filepath.Join(opts.outputDir, "raw"), snapshot)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "saved", path); err != nil {
			return err
		}
	}
	if host.Collected() {
		if err := writeGraph(cmd.OutOrStdout(), cmd.ErrOrStderr(), opts.outputDir, []model.Snapshot{snapshot}); err != nil {
			return err
		}
	}
	return hostError(host)
}

func readPassword(in io.Reader, prompt io.Writer, username string) (auth.Secret, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		_, _ = fmt.Fprintf(prompt, "Password for %s: ", username)
		password, err := term.ReadPassword(int(f.Fd()))
		_, _ = fmt.Fprintln(prompt)
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		return auth.Secret(password), nil
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	return auth.Secret(strings.TrimRight(line, "\r\n")), nil
}

func printHost(w io.Writer, host model.Host) error {
	title := host.Target
	if host.Name != "" && !strings.EqualFold(host.Name, host.Target) {
		title = fmt.Sprintf("%s (%s)", host.Target, host.Name)
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if host.Collected() {
		_, _ = fmt.Fprintf(table, "%s: %s, virtual machines: %d\n", title, host.Status, len(host.VMs))
	} else {
		_, _ = fmt.Fprintf(table, "%s: %s\n", title, host.Status)
	}
	if len(host.VMs) > 0 {
		_, _ = fmt.Fprintln(table, "\nNAME\tSTATE\tSHIELDED\tGUEST\tID")
	}
	for _, vm := range host.VMs {
		guest := "unknown"
		if vm.Guest != nil && vm.Guest.FQDN != "" {
			guest = vm.Guest.FQDN
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", vm.Name, vm.State, yesNo(vm.Shielded), guest, vm.ID)
	}
	if len(host.HyperVAdmins) > 0 {
		_, _ = fmt.Fprintln(table, "\nHYPER-V ADMINISTRATORS")
	}
	for _, a := range host.HyperVAdmins {
		line := strings.TrimSpace(a.SID + " " + a.Name)
		if a.Local {
			line += " (local account)"
		}
		_, _ = fmt.Fprintln(table, line)
	}
	for _, p := range host.Parts {
		if p.Status != model.PartOK {
			_, _ = fmt.Fprintf(table, "warning: %s: %s: %s\n", p.Name, p.Status, p.Error)
		}
	}
	return table.Flush()
}

func yesNo(v *bool) string {
	switch {
	case v == nil:
		return "unknown"
	case *v:
		return "yes"
	}
	return "no"
}

var hints = map[model.HostStatus]string{
	model.StatusNoRights:    "the account needs to be in Hyper-V Administrators or in local Administrators of the host",
	model.StatusAuthFailed:  "check the user name and the password; a host that has just started may also reject domain accounts for a few minutes",
	model.StatusNotHyperV:   "the Hyper-V role is not installed on this host",
	model.StatusUnreachable: "TCP port 135 and the dynamic RPC ports must be open",
}

// hostError turns the status into the exit code: 2 for incomplete data, 1
// when nothing was collected.
func hostError(host model.Host) error {
	switch host.Status {
	case model.StatusOK:
		return nil
	case model.StatusPartial:
		return &exitError{code: 2, err: errors.New("some data could not be read, see the warnings")}
	}
	err := errors.New(host.Error)
	if hint, ok := hints[host.Status]; ok {
		err = fmt.Errorf("%w\nhint: %s", err, hint)
	}
	return err
}
