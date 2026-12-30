package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Keller-EC/HyperVHound/internal/auth"
	"github.com/Keller-EC/HyperVHound/internal/directory"
	"github.com/Keller-EC/HyperVHound/internal/hyperv"
	"github.com/Keller-EC/HyperVHound/internal/localgroup"
	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/output"
	"github.com/Keller-EC/HyperVHound/internal/resolve"
	"github.com/Keller-EC/HyperVHound/internal/runner"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

type collectOptions struct {
	targets        []string
	targetFile     string
	discover       bool
	dc             string
	ldapScheme     string
	noLDAP         bool
	username       string
	domain         string
	password       string
	outputDir      string
	saveRaw        bool
	notes          bool
	connectTimeout time.Duration
	hostTimeout    time.Duration
	workers        int
}

func newCollectCommand(version string) *cobra.Command {
	var opts collectOptions
	cmd := &cobra.Command{
		Use:   "collect {-t HOSTS | --target-file FILE | --discover} -u USER",
		Short: "Read Hyper-V hosts and write files for BloodHound",
		Example: `  hypervhound collect -t HV01 -d contoso.local -u collector
  hypervhound collect -t HV01,HV02 --target-file hosts.txt -d contoso.local -u collector
  hypervhound collect --discover -d contoso.local -u collector --dc 192.0.2.11
  hypervhound collect -t 192.0.2.10 -d HV01 -u Administrator --no-ldap`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCollect(cmd, opts, version)
		},
	}
	flags := cmd.Flags()
	flags.StringSliceVarP(&opts.targets, "target", "t", nil, "Hyper-V hosts, names or IP addresses separated by commas")
	flags.StringVar(&opts.targetFile, "target-file", "", "file with one host per line, # starts a comment")
	flags.BoolVar(&opts.discover, "discover", false, "find the Hyper-V hosts in Active Directory instead of a list")
	flags.StringVar(&opts.dc, "dc", "", "domain controller, name or IP address (default: from DNS)")
	flags.StringVar(&opts.ldapScheme, "ldap-scheme", directory.SchemeAuto, "how to connect to it: "+strings.Join(directory.Schemes, ", "))
	flags.BoolVar(&opts.noLDAP, "no-ldap", false, "do not use Active Directory, the graph will not be linked to it")
	flags.StringVarP(&opts.username, "username", "u", "", `account, USER with -d, DOMAIN\USER or USER@DOMAIN`)
	flags.StringVarP(&opts.domain, "domain", "d", "", "domain of the account, or the host name for a local one")
	flags.StringVarP(&opts.password, "password", "p", "", "password, visible in the process list; asked for or read from stdin when omitted")
	flags.StringVarP(&opts.outputDir, "output", "o", "out", "output directory")
	flags.BoolVar(&opts.saveRaw, "save-raw", false, "also save the collected data to OUTPUT/raw as JSON for the build command")
	flags.BoolVar(&opts.notes, "notes", false, "also read the notes of the machines, they may contain passwords")
	flags.DurationVar(&opts.connectTimeout, "connect-timeout", 5*time.Second, "time to wait for the host to answer")
	flags.DurationVar(&opts.hostTimeout, "host-timeout", 2*time.Minute, "time limit for the whole host")
	flags.IntVar(&opts.workers, "workers", 10, "number of hosts collected at the same time")
	return cmd
}

func runCollect(cmd *cobra.Command, opts collectOptions, version string) error {
	listed := len(opts.targets) > 0 || opts.targetFile != ""
	switch {
	case !listed && !opts.discover:
		return errors.New("no target: use -t, --target-file or --discover")
	case listed && opts.discover:
		return errors.New("--discover excludes -t and --target-file")
	case opts.noLDAP && (opts.discover || opts.dc != ""):
		return errors.New("--no-ldap excludes --discover and --dc")
	case !slices.Contains(directory.Schemes, opts.ldapScheme):
		return fmt.Errorf("--ldap-scheme: unknown value %q", opts.ldapScheme)
	}
	if opts.connectTimeout <= 0 || opts.hostTimeout <= 0 {
		return errors.New("timeouts must be positive")
	}
	if opts.workers <= 0 {
		return errors.New("--workers must be positive")
	}
	var targets []string
	if listed {
		var err error
		if targets, err = readTargets(opts.targets, opts.targetFile); err != nil {
			return err
		}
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

	var dir *directory.Client
	if !opts.noLDAP {
		dir, err = connectDirectory(cmd.Context(), opts, creds)
		if err != nil {
			hint := "set the domain controller with --dc, or use --no-ldap to collect hosts without it"
			if errors.Is(err, directory.ErrLoginFailed) {
				hint = "check the user name and the password; a local account of the host needs --no-ldap"
			}
			return fmt.Errorf("active directory: %w\nhint: %s", err, hint)
		}
		defer func() { _ = dir.Close() }()
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "connected to the domain %s over %s\n", dir.Domain(), dir.Scheme())
	}
	if opts.discover {
		if targets, err = discover(cmd.ErrOrStderr(), dir); err != nil {
			return err
		}
	}
	c := collector{opts: opts, creds: creds, dir: dir, version: version, out: cmd.OutOrStdout(), log: cmd.ErrOrStderr()}
	return c.run(cmd.Context(), targets)
}

type collector struct {
	opts     collectOptions
	creds    auth.Credentials
	dir      *directory.Client // nil with --no-ldap
	version  string
	out, log io.Writer
}

func (c collector) run(ctx context.Context, targets []string) error {
	// The directory has already checked the password.
	gate := runner.NewGate(c.dir != nil)
	r := runner.Runner{
		HostTimeout: c.opts.hostTimeout,
		Workers:     c.opts.workers,
		Options:     hyperv.Options{Notes: c.opts.notes},
		Dial: func(ctx context.Context, target string) (runner.Session, error) {
			return c.dial(ctx, target, gate)
		},
	}

	report := output.Report{ToolVersion: c.version, Started: time.Now(), Hints: hints}
	if c.dir != nil {
		report.Domain = c.dir.Domain()
	}
	var snapshots []model.Snapshot
	var saveErr error
	finished := 0
	report.Results = r.CollectAll(ctx, targets, func(result *runner.Result) {
		host := &result.Host
		if c.dir != nil && host.Status != model.StatusCanceled {
			resolve.Host(c.dir, host)
		}
		finished++
		if len(targets) > 1 && host.Status != model.StatusCanceled {
			_, _ = fmt.Fprintf(c.log, "[%d/%d] %s: %s\n", finished, len(targets), host.Target, host.Status)
		}
		snapshot, err := c.save(*host)
		saveErr = errors.Join(saveErr, err)
		// A host that is known to the directory but could not be read stays in
		// the graph with its status, so that the gap is visible. A canceled
		// host has no status of its own.
		if host.Collected() || host.ComputerSID != "" && host.Status != model.StatusCanceled {
			snapshots = append(snapshots, snapshot)
		}
	})
	report.Finished = time.Now()

	if len(targets) == 1 {
		if err := printHost(c.out, report.Results[0].Host); err != nil {
			return err
		}
	} else if err := report.WriteSummary(c.out); err != nil {
		return err
	}
	if len(snapshots) > 0 {
		var err error
		if report.Warnings, err = writeGraph(c.out, c.log, c.opts.outputDir, snapshots); err != nil {
			return err
		}
	}
	path, err := output.WriteReport(c.opts.outputDir, report)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(c.out, "saved", path); err != nil {
		return err
	}
	if saveErr != nil {
		return saveErr
	}
	return resultsError(report.Results)
}

func (c collector) save(host model.Host) (model.Snapshot, error) {
	snapshot := model.Snapshot{
		FormatVersion: model.FormatVersion,
		ToolVersion:   c.version,
		CollectedAt:   time.Now().UTC().Truncate(time.Second),
		Host:          host,
	}
	if !c.opts.saveRaw || host.Status == model.StatusCanceled {
		return snapshot, nil
	}
	_, err := output.WriteSnapshot(filepath.Join(c.opts.outputDir, "raw"), snapshot)
	return snapshot, err
}

// dial is called from several goroutines at once.
func (c collector) dial(ctx context.Context, target string, gate *runner.Gate) (runner.Session, error) {
	addresses := []string{target}
	if c.dir != nil {
		var err error
		if addresses, err = c.dir.LookupHost(ctx, target); err != nil {
			return runner.Session{}, fmt.Errorf("%w: %w", wmi.ErrUnreachable, err)
		}
	}
	var address string
	var err error
	for _, address = range addresses {
		if err = wmi.Probe(ctx, address, c.opts.connectTimeout); err == nil {
			break
		}
	}
	if err != nil {
		return runner.Session{}, err
	}
	var client *wmi.Client
	err = gate.Login(ctx, func() (err error) {
		client, err = wmi.Dial(ctx, address, c.creds)
		return err
	})
	if err != nil {
		return runner.Session{}, err
	}
	return runner.Session{
		Client: client,
		Admins: func(ctx context.Context) ([]model.Principal, error) {
			samr := func(ctx context.Context) ([]model.Principal, error) {
				return localgroup.ReadSAMR(ctx, address, c.creds, c.opts.connectTimeout)
			}
			return localgroup.Read(ctx, samr, client)
		},
	}, nil
}

func connectDirectory(ctx context.Context, opts collectOptions, creds auth.Credentials) (*directory.Client, error) {
	servers := []string{opts.dc}
	if opts.dc == "" {
		domain := creds.DNSDomain()
		if domain == "" {
			return nil, errors.New("the DNS name of the domain is unknown, give it with -d")
		}
		var err error
		if servers, err = directory.FindControllers(ctx, domain); err != nil {
			return nil, err
		}
	}
	return directory.Connect(ctx, directory.Options{
		Servers: servers, Scheme: opts.ldapScheme, Credentials: creds, ConnectTimeout: opts.connectTimeout,
	})
}

func discover(log io.Writer, dir *directory.Client) ([]string, error) {
	computers, err := dir.HyperVHosts()
	if err != nil {
		return nil, err
	}
	var targets []string
	for _, c := range computers {
		switch {
		case c.Disabled:
			_, _ = fmt.Fprintf(log, "skipped %s: the computer account is disabled\n", c.Name)
		case c.DNSName == "":
			_, _ = fmt.Fprintf(log, "warning: skipped %s: it has no DNS name\n", c.Name)
		default:
			targets = append(targets, wmi.CleanText(c.DNSName))
		}
	}
	slices.Sort(targets)
	_, _ = fmt.Fprintf(log, "Hyper-V hosts in the directory: %d\n", len(targets))
	if len(targets) == 0 {
		return nil, errors.New("no Hyper-V hosts found in the directory, use -t")
	}
	return targets, nil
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

func shieldingLabel(vm model.VM) string {
	if vm.Shielded == nil && vm.IsShielded() {
		return "configured"
	}
	return yesNo(vm.Shielded)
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
		_, _ = fmt.Fprintln(table, "\nNAME\tSTATE\tSHIELDED\tGUEST\tAD COMPUTER\tID")
	}
	for _, vm := range host.VMs {
		guest := "unknown"
		if vm.Guest != nil && vm.Guest.FQDN != "" {
			guest = vm.Guest.FQDN
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n", vm.Name, vm.State, shieldingLabel(vm), guest, computerLabel(vm.Computer), vm.ID)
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

func computerLabel(c *model.Computer) string {
	switch {
	case c == nil:
		return "-"
	case !c.ByGuestName:
		return "maybe " + c.Name
	}
	return c.Name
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
	model.StatusAuthFailed:  "check the user name and the password, and whether the account is disabled, locked or has to change its password; a host that has just started may also reject domain accounts for a few minutes",
	model.StatusNotHyperV:   "the Hyper-V role is not installed on this host",
	model.StatusUnreachable: "TCP port 135 and the dynamic RPC ports must be open",
	model.StatusTimeout:     "the host is overloaded or has no connection to its domain controller; --host-timeout gives it more time",
	model.StatusCanceled:    "the program was stopped before these hosts were finished",
}

// resultsError is hostError for a list: 1 only if no host was read.
func resultsError(results []runner.Result) error {
	if len(results) == 1 {
		return hostError(results[0].Host)
	}
	read, complete := 0, 0
	for _, r := range results {
		if r.Host.Collected() {
			read++
		}
		if r.Host.Status == model.StatusOK {
			complete++
		}
	}
	if complete == len(results) {
		return nil
	}
	err := &exitError{code: 2, err: fmt.Errorf("of %d hosts %d could not be read and %d are incomplete, see the report", len(results), len(results)-read, read-complete)}
	if read == 0 {
		err.code = 1
	}
	return err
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
