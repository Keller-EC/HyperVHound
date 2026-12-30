// Package hyperv reads the virtual machines of one Hyper-V host.
package hyperv

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

const (
	namespace       = `root\virtualization\v2`
	systemNamespace = `root\cimv2`
)

// Properties are listed one by one: Notes and GuestExchangeItems hold free
// text of administrators, sometimes with passwords. Only queryNotes may read
// Notes, and nothing may read GuestExchangeItems.
const (
	queryRights   = "SELECT Name FROM Msvm_VirtualSystemManagementService"
	queryMachines = "SELECT Name, ElementName, EnabledState, ReplicationMode FROM Msvm_ComputerSystem"
	// Without the filter the class also returns templates and checkpoints.
	querySettings  = "SELECT VirtualSystemIdentifier, VirtualSystemSubType, Version, SecureBootEnabled FROM Msvm_VirtualSystemSettingData WHERE VirtualSystemType = 'Microsoft:Hyper-V:System:Realized'"
	querySecurity  = "SELECT InstanceID, TpmEnabled, ShieldingRequested FROM Msvm_SecuritySettingData"
	queryShielding = "SELECT SystemName, Shielded FROM Msvm_SecurityElement"
	queryService   = "SELECT State FROM Win32_Service WHERE Name = 'vmms'"
	queryComputer  = "SELECT DNSHostName, Domain, DomainRole FROM Win32_ComputerSystem"
	queryGuests    = "SELECT SystemName, GuestIntrinsicExchangeItems FROM Msvm_KvpExchangeComponent"
	queryNotes     = "SELECT VirtualSystemIdentifier, Notes FROM Msvm_VirtualSystemSettingData WHERE VirtualSystemType = 'Microsoft:Hyper-V:System:Realized'"
)

// ErrNoRights means that Hyper-V hides its objects from the account.
var ErrNoRights = errors.New("the account has no Hyper-V rights on this host")

// ErrServiceStopped means that Hyper-V is installed but does not work.
var ErrServiceStopped = errors.New("the Hyper-V service vmms is not running on this host")

// Querier runs read-only WQL queries against a single host.
type Querier interface {
	Query(ctx context.Context, namespace, wql string) ([]wmi.Object, error)
	Close(ctx context.Context) error
}

var guidPattern = regexp.MustCompile(`(?i)[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

// findGUID returns the first GUID in s in upper case.
func findGUID(s string) string { return strings.ToUpper(guidPattern.FindString(s)) }

// Inventory is the data of one host.
type Inventory struct {
	HostName         string
	FQDN             string
	Domain           string
	DomainController bool
	VMs              []model.VM
	Parts            []model.Part
}

// Options select data that is not read by default.
type Options struct {
	// Notes reads the notes of the machines, which may contain passwords.
	Notes bool
}

type partQuery struct {
	name, wql, key string
	apply          func(*model.VM, wmi.Object) error
}

// Collect reads the inventory. It fails only when the list of machines cannot
// be read. Other failures are recorded in Parts and leave fields unknown.
func Collect(ctx context.Context, q Querier, opts Options) (Inventory, error) {
	var inv Inventory

	// Hyper-V answers an account without rights with an empty list and no
	// error. The management service is always visible with rights, so its
	// absence tells "no rights" from "no machines".
	service, err := q.Query(ctx, namespace, queryRights)
	if err != nil {
		return inv, fmt.Errorf("check rights: %w", err)
	}
	if len(service) == 0 {
		// It is also absent when the service itself is stopped.
		service, err := q.Query(ctx, systemNamespace, queryService)
		if err == nil && len(service) == 1 {
			if state, ok := service[0].String("State"); ok && state != "Running" {
				return inv, fmt.Errorf("%w: %s", ErrServiceStopped, wmi.CleanText(state))
			}
		}
		return inv, ErrNoRights
	}

	machines, err := q.Query(ctx, namespace, queryMachines)
	if err != nil {
		return inv, fmt.Errorf("list machines: %w", err)
	}
	index := map[string]int{}
	for _, row := range machines {
		name, _ := row.String("Name")
		display, _ := row.String("ElementName")
		id := findGUID(name)
		// The host is listed next to its guests, with a computer name in
		// place of the GUID. Caption is no help, it depends on the language.
		if id == "" || len(id) != len(name) {
			inv.HostName = wmi.CleanText(name)
			continue
		}
		index[id] = len(inv.VMs)
		inv.VMs = append(inv.VMs, model.VM{
			ID:              id,
			Name:            wmi.CleanText(display),
			State:           enumName(row, "EnabledState", stateNames),
			ReplicationMode: enumName(row, "ReplicationMode", replicationNames),
		})
	}
	inv.Parts = append(inv.Parts, model.Part{Name: "machines", Status: model.PartOK})

	parts := []partQuery{
		{"settings", querySettings, "VirtualSystemIdentifier", applySettings},
		{"security", querySecurity, "InstanceID", applySecurity},
		{"shielding", queryShielding, "SystemName", applyShielding},
		{"guests", queryGuests, "SystemName", applyGuest},
	}
	if opts.Notes {
		parts = append(parts, partQuery{"notes", queryNotes, "VirtualSystemIdentifier", applyNotes})
	}
	for _, p := range parts {
		inv.Parts = append(inv.Parts, inv.collectPart(ctx, q, index, p))
	}
	inv.Parts = append(inv.Parts, inv.collectComputer(ctx, q))
	return inv, nil
}

// collectComputer reads the domain of the host. IDs of well-known groups in
// BloodHound contain it.
func (inv *Inventory) collectComputer(ctx context.Context, q Querier) model.Part {
	part := model.Part{Name: "computer", Status: model.PartFailed}
	rows, err := q.Query(ctx, systemNamespace, queryComputer)
	if err != nil {
		part.Error = err.Error()
		return part
	}
	if len(rows) != 1 {
		part.Error = fmt.Sprintf("expected one computer, got %d", len(rows))
		return part
	}
	name, _ := rows[0].String("DNSHostName")
	domain, _ := rows[0].String("Domain")
	role, ok := rows[0].Int("DomainRole")
	if !ok {
		part.Error = "the domain role is unknown"
		return part
	}
	// 0 and 2 are computers in a workgroup, 4 and 5 are domain controllers:
	// https://learn.microsoft.com/en-us/windows/win32/cimwin32prov/win32-computersystem
	if role != 0 && role != 2 {
		inv.Domain = strings.ToLower(wmi.CleanText(domain))
		if name = wmi.CleanText(name); name != "" && inv.Domain != "" {
			inv.FQDN = strings.ToLower(name) + "." + inv.Domain
		}
	}
	inv.DomainController = role >= 4
	part.Status = model.PartOK
	return part
}

func (inv *Inventory) collectPart(ctx context.Context, q Querier, index map[string]int, p partQuery) model.Part {
	rows, err := q.Query(ctx, namespace, p.wql)
	if errors.Is(err, wmi.ErrClassNotFound) {
		return model.Part{Name: p.name, Status: model.PartUnsupported, Error: err.Error()}
	}
	if err != nil {
		return model.Part{Name: p.name, Status: model.PartFailed, Error: err.Error()}
	}
	var failed error
	for _, row := range rows {
		id, _ := row.String(p.key)
		// Rows of checkpoints and of the host match no machine.
		i, ok := index[findGUID(id)]
		if !ok {
			continue
		}
		if err := p.apply(&inv.VMs[i], row); err != nil && failed == nil {
			failed = fmt.Errorf("machine %s: %w", inv.VMs[i].ID, err)
		}
	}
	if failed != nil {
		return model.Part{Name: p.name, Status: model.PartFailed, Error: failed.Error()}
	}
	return model.Part{Name: p.name, Status: model.PartOK}
}

func applySettings(vm *model.VM, row wmi.Object) error {
	// The subtype looks like "Microsoft:Hyper-V:SubType:2".
	if subtype, ok := row.String("VirtualSystemSubType"); ok {
		if n, err := strconv.Atoi(subtype[strings.LastIndex(subtype, ":")+1:]); err == nil {
			vm.Generation = &n
		}
	}
	if version, ok := row.String("Version"); ok {
		vm.ConfigVersion = wmi.CleanText(version)
	}
	vm.SecureBootEnabled = boolProperty(row, "SecureBootEnabled")
	return nil
}

func applySecurity(vm *model.VM, row wmi.Object) error {
	vm.VTPMEnabled = boolProperty(row, "TpmEnabled")
	vm.ShieldingRequested = boolProperty(row, "ShieldingRequested")
	return nil
}

func applyShielding(vm *model.VM, row wmi.Object) error {
	vm.Shielded = boolProperty(row, "Shielded")
	return nil
}

func applyGuest(vm *model.VM, row wmi.Object) error {
	items, _ := row.Strings("GuestIntrinsicExchangeItems")
	guest, err := parseGuest(items)
	vm.Guest = guest
	return err
}

func applyNotes(vm *model.VM, row wmi.Object) error {
	lines, _ := row.Strings("Notes")
	vm.Notes = wmi.CleanNote(strings.Join(lines, "\n"))
	return nil
}

func boolProperty(row wmi.Object, name string) *bool {
	if v, ok := row.Bool(name); ok {
		return &v
	}
	return nil
}

// Values of Msvm_ComputerSystem.EnabledState:
// https://learn.microsoft.com/en-us/windows/win32/hyperv_v2/msvm-computersystem
var stateNames = map[int64]string{
	2:  "running",
	3:  "off",
	4:  "stopping",
	6:  "saved",
	9:  "paused",
	10: "starting",
}

var replicationNames = map[int64]string{
	0: "none",
	1: "primary",
	2: "replica",
	3: "test_replica",
	4: "extended_replica",
}

func enumName(row wmi.Object, property string, names map[int64]string) string {
	v, ok := row.Int(property)
	if !ok {
		return ""
	}
	if name, ok := names[v]; ok {
		return name
	}
	return fmt.Sprintf("other_%d", v)
}
