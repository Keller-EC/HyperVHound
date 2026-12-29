package output

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/runner"
)

// Report describes one run for a person. The graph files show only what was
// found, the report also shows what is missing and why.
type Report struct {
	ToolVersion string
	// Domain is empty if Active Directory was not used.
	Domain   string
	Started  time.Time
	Finished time.Time
	Results  []runner.Result
	Warnings []string
	// Hints explains the statuses of hosts that could not be read.
	Hints map[model.HostStatus]string
}

// Statuses in the order of the report, the most useful first.
var statuses = []model.HostStatus{
	model.StatusOK, model.StatusPartial, model.StatusNoRights, model.StatusAuthFailed, model.StatusNotHyperV,
	model.StatusUnreachable, model.StatusTimeout, model.StatusError, model.StatusCanceled,
}

// WriteSummary prints the number of hosts for every status and one line per
// host.
func (r Report) WriteSummary(w io.Writer) error {
	count := map[model.HostStatus]int{}
	machines := 0
	for _, x := range r.Results {
		count[x.Host.Status]++
		machines += len(x.Host.VMs)
	}
	var counts []string
	for _, s := range statuses {
		if count[s] > 0 {
			counts = append(counts, fmt.Sprintf("%s %d", s, count[s]))
		}
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(table, "hosts: %d (%s), virtual machines: %d\n\n", len(r.Results), strings.Join(counts, ", "), machines)
	_, _ = fmt.Fprintln(table, "TARGET\tHOST\tSTATUS\tMACHINES\tIN AD\tADMINS\tTIME")
	for _, x := range r.Results {
		h := x.Host
		vms, inAD, admins := "-", "-", "-"
		if h.Collected() {
			linked := 0
			for _, vm := range h.VMs {
				if vm.Computer != nil && vm.Computer.ByGuestName {
					linked++
				}
			}
			vms, inAD = fmt.Sprint(len(h.VMs)), fmt.Sprint(linked)
			if h.PartOK(model.PartAdmins) {
				admins = fmt.Sprint(len(h.HyperVAdmins))
			}
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", h.Target, cmp.Or(h.Name, "-"), h.Status, vms, inAD, admins, x.Duration.Round(100*time.Millisecond))
	}
	return table.Flush()
}

// WriteReport saves the report as a text file and returns its path.
func WriteReport(dir string, r Report) (string, error) {
	var out bytes.Buffer
	_, _ = fmt.Fprintf(&out, "HyperVHound %s\nstarted:  %s\nduration: %s\ndomain:   %s\n\n", r.ToolVersion,
		r.Started.UTC().Format(time.RFC3339), r.Finished.Sub(r.Started).Round(time.Second), cmp.Or(r.Domain, "not used"))
	if err := r.WriteSummary(&out); err != nil {
		return "", fmt.Errorf("write report: %w", err)
	}
	r.writeProblems(&out)
	if len(r.Warnings) > 0 {
		_, _ = fmt.Fprintln(&out, "\nWARNINGS OF THE GRAPH")
		for _, w := range r.Warnings {
			_, _ = fmt.Fprintln(&out, "-", w)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	path := filepath.Join(dir, r.Finished.UTC().Format("20060102150405")+"_report.txt")
	if err := writeFile(path, out.Bytes()); err != nil {
		return "", fmt.Errorf("write report: %w", err)
	}
	return path, nil
}

func (r Report) writeProblems(w io.Writer) {
	for _, status := range statuses {
		var lines []string
		for _, x := range r.Results {
			if x.Host.Status == status {
				lines = append(lines, problems(x.Host)...)
			}
		}
		if len(lines) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(w, "\n%s\n", strings.ToUpper(string(status)))
		if hint := r.Hints[status]; hint != "" {
			_, _ = fmt.Fprintf(w, "hint: %s\n", hint)
		}
		for _, line := range lines {
			_, _ = fmt.Fprintln(w, "-", line)
		}
	}
}

func problems(h model.Host) []string {
	var lines []string
	if h.Error != "" {
		lines = append(lines, h.Target+": "+oneLine(h.Error))
	}
	for _, p := range h.Parts {
		if p.Status != model.PartOK {
			lines = append(lines, fmt.Sprintf("%s: %s %s: %s", h.Target, p.Name, p.Status, oneLine(p.Error)))
		}
	}
	return lines
}

func oneLine(s string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(s, "\n"), func(l string) bool { return strings.TrimSpace(l) == "" }), "; ")
}
