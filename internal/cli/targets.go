package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// readTargets joins the names from the command line with the lines of a file.
// Every host is returned once: a second login brings nothing new, and both
// snapshots would go to the same file.
func readTargets(names []string, file string) ([]string, error) {
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read targets: %w", err)
		}
		// Notepad may put a byte order mark at the start.
		for line := range strings.Lines(strings.TrimPrefix(string(data), "\ufeff")) {
			line, _, _ = strings.Cut(line, "#")
			names = append(names, line)
		}
	}
	var targets []string
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if i := strings.IndexFunc(name, notInHostName); i >= 0 {
			return nil, fmt.Errorf("target %q: unexpected character %q, give one host name or IP address per entry", name, name[i:i+1])
		}
		if key := strings.ToLower(name); !seen[key] {
			seen[key] = true
			targets = append(targets, name)
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("the list of targets is empty")
	}
	return targets, nil
}

// The colon and the percent sign are for IPv6 addresses.
func notInHostName(r rune) bool {
	return r <= ' ' || strings.ContainsRune(`,;/\"'*?<>|@=()[]{}`, r) || r == 0x7f || r == '\ufffd'
}
