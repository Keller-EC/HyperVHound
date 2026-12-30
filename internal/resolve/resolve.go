// Package resolve connects a collected host with Active Directory: the host
// and its guests with their computers, administrators with their SIDs.
package resolve

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/directory"
	"github.com/Keller-EC/HyperVHound/internal/model"
)

// Directory is the part of directory.Client that is needed here.
type Directory interface {
	Domain() string
	NetBIOS() string
	Computers(dnsNames, accountNames []string) ([]directory.Computer, error)
	HaveGuestRecord(computers []directory.Computer) (map[string]bool, error)
	AccountSIDs(names []string) (map[string]string, error)
}

// Host adds what the directory knows to the host. A failure is recorded as a
// part of the host, like any other part that could not be read.
func Host(dir Directory, h *model.Host) {
	part := model.Part{Name: "directory", Status: model.PartOK}
	if err := errors.Join(resolveComputers(dir, h), resolveAdmins(dir, h)); err != nil {
		part.Status, part.Error = model.PartFailed, err.Error()
	}
	h.Parts = append(h.Parts, part)
	h.UpdateStatus()
}

func resolveComputers(dir Directory, h *model.Host) error {
	names := nameSet{}
	hostNames := namesOfHost(dir, h)
	names.add(hostNames)
	for _, vm := range h.VMs {
		names.add(namesOfVM(dir, vm))
	}
	computers, err := dir.Computers(names.dns, names.accounts)
	if err != nil {
		return err
	}
	index := newIndex(computers)

	var guests []directory.Computer
	matched := map[int]directory.Computer{}
	var problems []error
	for i, vm := range h.VMs {
		computer, ok, err := index.find(namesOfVM(dir, vm))
		if err != nil {
			problems = append(problems, fmt.Errorf("machine %s: %w", vm.Name, err))
		}
		if ok {
			matched[i] = computer
			guests = append(guests, computer)
		}
	}
	records, err := dir.HaveGuestRecord(guests)
	if err != nil {
		return err
	}
	for i, computer := range matched {
		vm := &h.VMs[i]
		vm.Computer = &model.Computer{
			SID:         computer.SID,
			Name:        computer.Name,
			ByGuestName: guestName(*vm) != "",
			GuestRecord: records[computer.DN],
		}
	}

	host, ok, err := index.find(hostNames)
	switch {
	case ok:
		h.ComputerSID = host.SID
		if h.FQDN == "" {
			h.FQDN = strings.ToLower(host.DNSName)
		}
	case err != nil:
		problems = append(problems, err)
	case !h.Collected() || h.Domain == "":
		// A host outside a domain has no computer account.
	case !strings.EqualFold(h.Domain, dir.Domain()):
		problems = append(problems, fmt.Errorf("the host is in the domain %s, but the search was in %s", h.Domain, dir.Domain()))
	default:
		problems = append(problems, fmt.Errorf("the computer %s was not found in %s", h.FQDN, dir.Domain()))
	}
	return errors.Join(problems...)
}

// names are the names under which one computer may be found. The account name
// is used only if the DNS name finds nothing.
type names struct{ dns, account string }

func namesOfHost(dir Directory, h *model.Host) names {
	if h.Collected() {
		n := names{dns: strings.ToLower(h.FQDN)}
		if strings.EqualFold(h.Domain, dir.Domain()) {
			n.account = strings.ToLower(h.Name)
		}
		return n
	}
	// The host told nothing, only the name from the command line is left.
	if net.ParseIP(h.Target) != nil {
		return names{}
	}
	return namesOf(dir, h.Target)
}

func namesOf(dir Directory, name string) names {
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	switch {
	case name == "":
		return names{}
	case strings.Contains(name, "."):
		return names{dns: name}
	}
	return names{dns: name + "." + dir.Domain(), account: name}
}

func guestName(vm model.VM) string {
	if vm.Guest == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(vm.Guest.FQDN, "."))
}

// namesOfVM prefers the name that the guest reports. The label of the machine
// is a guess and must not replace a name that is not in the directory.
func namesOfVM(dir Directory, vm model.VM) names {
	guest := guestName(vm)
	switch {
	case guest == "":
		return namesOf(dir, vm.Name)
	case !strings.Contains(guest, "."):
		// A computer of a domain reports a full name.
		return names{}
	}
	return names{dns: guest}
}

type nameSet struct{ dns, accounts []string }

func (s *nameSet) add(n names) {
	if n.dns != "" {
		s.dns = append(s.dns, n.dns)
	}
	if n.account != "" {
		s.accounts = append(s.accounts, n.account)
	}
}

type index struct {
	dns, account map[string][]directory.Computer
}

func newIndex(computers []directory.Computer) index {
	ix := index{map[string][]directory.Computer{}, map[string][]directory.Computer{}}
	for _, c := range computers {
		if c.DNSName != "" {
			key := strings.ToLower(c.DNSName)
			ix.dns[key] = append(ix.dns[key], c)
		}
		key := strings.ToLower(c.Name)
		ix.account[key] = append(ix.account[key], c)
	}
	return ix
}

// find reports an error if several computers have the name: a wrong choice
// would hide the right path without a trace.
func (ix index) find(n names) (directory.Computer, bool, error) {
	var found []directory.Computer
	if n.dns != "" {
		found = ix.dns[n.dns]
	}
	if len(found) == 0 && n.account != "" {
		found = ix.account[n.account]
	}
	// An old disabled account often keeps the DNS name of its successor.
	if len(found) > 1 {
		var enabled []directory.Computer
		for _, c := range found {
			if !c.Disabled {
				enabled = append(enabled, c)
			}
		}
		if len(enabled) != 1 {
			return directory.Computer{}, false, fmt.Errorf("%d computers in the directory have the name %s", len(found), n.dns)
		}
		found = enabled
	}
	if len(found) == 0 {
		return directory.Computer{}, false, nil
	}
	return found[0], true, nil
}

// resolveAdmins finds the SIDs of administrators that WMI knows only by name.
func resolveAdmins(dir Directory, h *model.Host) error {
	account := func(p model.Principal) (string, bool) {
		domain, name, ok := strings.Cut(p.Name, `\`)
		return name, ok && p.SID == "" && strings.EqualFold(domain, dir.NetBIOS())
	}
	var unknown []string
	for _, p := range h.HyperVAdmins {
		if name, ok := account(p); ok {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sids, err := dir.AccountSIDs(unknown)
	if err != nil {
		return err
	}
	complete := true
	for i := range h.HyperVAdmins {
		p := &h.HyperVAdmins[i]
		if name, ok := account(*p); ok {
			p.SID = sids[strings.ToLower(name)]
		}
		complete = complete && p.SID != ""
	}
	// The list has members only if nothing but SIDs was missing.
	if complete {
		h.SetPart(model.Part{Name: model.PartAdmins, Status: model.PartOK})
	}
	return nil
}
