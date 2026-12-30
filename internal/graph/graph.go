// Package graph turns collected hosts into BloodHound OpenGraph data.
package graph

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
)

// SourceKind marks the nodes of this collector in BloodHound.
const SourceKind = "HyperV"

// Node and relationship kinds. Whether a relationship is traversable is
// defined in schema/schema.json for the whole kind.
const (
	KindHost = "HyperV_Host"
	KindVM   = "HyperV_VM"

	KindAdminOf    = "HyperV_AdminOf"
	KindRuns       = "HyperV_Runs"
	KindControlsVM = "HyperV_ControlsVM"
	KindHostsVM    = "HyperV_HostsVM"
	KindGuestIs    = "HyperV_GuestIs"
	KindPossible   = "HyperV_PossibleGuest"
)

// Document is one OpenGraph file.
type Document struct {
	Metadata *Metadata `json:"metadata,omitempty"`
	Graph    Graph     `json:"graph"`
}

// Metadata applies to all nodes of a document.
type Metadata struct {
	SourceKind string `json:"source_kind"`
}

// Graph is a list of nodes and edges.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node is an object in the graph.
type Node struct {
	ID         string         `json:"id"`
	Kinds      []string       `json:"kinds"`
	Properties map[string]any `json:"properties"`
}

// Edge is a directed relationship.
type Edge struct {
	Kind       string         `json:"kind"`
	Start      Endpoint       `json:"start"`
	End        Endpoint       `json:"end"`
	Properties map[string]any `json:"properties,omitempty"`
}

// Endpoint refers to a node by its ID.
type Endpoint struct {
	MatchBy string `json:"match_by"`
	Value   string `json:"value"`
}

// Result holds the two files of an upload. ADLinks has no source kind:
// BloodHound would put it on the referenced AD computers too, and removing
// the Hyper-V data would then remove those computers.
type Result struct {
	HyperV   Document
	ADLinks  Document
	Warnings []string
}

// Build creates the graph. If a host was collected more than once, the latest
// successful snapshot is used.
func Build(snapshots []model.Snapshot) Result {
	b := builder{result: Result{
		HyperV:  Document{Metadata: &Metadata{SourceKind}, Graph: Graph{Nodes: []Node{}, Edges: []Edge{}}},
		ADLinks: Document{Graph: Graph{Nodes: []Node{}, Edges: []Edge{}}},
	}}

	snapshots = slices.Clone(snapshots)
	slices.SortStableFunc(snapshots, func(x, y model.Snapshot) int {
		if x.Host.Collected() != y.Host.Collected() {
			if x.Host.Collected() {
				return -1
			}
			return 1
		}
		return y.CollectedAt.Compare(x.CollectedAt)
	})
	seen := map[string]bool{}
	for _, s := range snapshots {
		id := hostID(s.Host)
		switch {
		case id == "":
			b.warn("%s: skipped, the host was not identified (%s)", s.Host.Target, s.Host.Status)
			continue
		case seen[id]:
			b.warn("%s: skipped, there is a better snapshot of the same host", s.Host.Target)
			continue
		}
		seen[id] = true
		b.addHost(id, s.Host)
	}

	b.markAmbiguousGuests()
	if b.notes > 0 {
		b.warn("the files contain the notes of virtual machines, which may hold passwords (machines with notes: %d)", b.notes)
	}

	slices.SortFunc(b.result.HyperV.Graph.Nodes, func(x, y Node) int { return cmp.Compare(x.ID, y.ID) })
	for _, edges := range [][]Edge{b.result.HyperV.Graph.Edges, b.result.ADLinks.Graph.Edges} {
		slices.SortFunc(edges, func(x, y Edge) int {
			return cmp.Or(cmp.Compare(x.Start.Value, y.Start.Value), cmp.Compare(x.End.Value, y.End.Value), cmp.Compare(x.Kind, y.Kind))
		})
	}
	return b.result
}

type builder struct {
	result Result
	notes  int // machines with notes
}

func (b *builder) warn(format string, args ...any) {
	b.result.Warnings = append(b.result.Warnings, fmt.Sprintf(format, args...))
}

func (b *builder) addHost(id string, h model.Host) {
	label := strings.ToUpper(cmp.Or(h.FQDN, h.Name, h.Target))
	props := map[string]any{
		"name":             "HYPER-V@" + label,
		"environmentid":    id,
		"collected":        h.Collected(),
		"collectionstatus": string(h.Status),
	}
	set(props, "hostname", h.Name)
	if h.Collected() {
		props["vmcount"] = len(h.VMs)
	}
	if h.ComputerSID != "" {
		sid := strings.ToUpper(h.ComputerSID)
		props["computersid"] = sid
		b.result.ADLinks.Graph.Edges = append(b.result.ADLinks.Graph.Edges, edge(KindRuns, sid, id))
	} else {
		b.warn("%s: the SID of the computer is unknown, the node %s is not linked to Active Directory", h.Target, id)
	}
	b.addAdmins(id, h, props)
	g := &b.result.HyperV.Graph
	g.Nodes = append(g.Nodes, Node{ID: id, Kinds: []string{KindHost}, Properties: props})

	prefix := strings.TrimSuffix(id, hostSuffix)
	for _, vm := range h.VMs {
		// Import-VM keeps the GUID, so a copy of a machine on another host
		// needs the host in its ID to stay a separate node.
		vmID := prefix + "-" + strings.ToUpper(vm.ID)
		g.Nodes = append(g.Nodes, Node{ID: vmID, Kinds: []string{KindVM}, Properties: vmProperties(vm, label, id)})
		if vm.Notes != "" {
			b.notes++
		}
		kind := KindControlsVM
		if vm.IsShielded() {
			kind = KindHostsVM
		}
		g.Edges = append(g.Edges, edge(kind, id, vmID))
		if vm.Computer != nil {
			b.addGuest(vmID, *vm.Computer)
		}
	}
}

func (b *builder) addGuest(vmID string, computer model.Computer) {
	kind := KindPossible
	if computer.ByGuestName {
		kind = KindGuestIs
	}
	e := edge(kind, vmID, strings.ToUpper(computer.SID))
	e.Properties = map[string]any{"scpconfirmed": computer.GuestRecord}
	b.result.ADLinks.Graph.Edges = append(b.result.ADLinks.Graph.Edges, e)
}

// markAmbiguousGuests marks machines that report the name of the same
// computer. They stay traversable: otherwise anyone could hide the path to a
// domain controller by giving its name to another machine.
func (b *builder) markAmbiguousGuests() {
	machines := map[string][]string{}
	for _, e := range b.result.ADLinks.Graph.Edges {
		if e.Kind == KindGuestIs {
			machines[e.End.Value] = append(machines[e.End.Value], e.Start.Value)
		}
	}
	for _, e := range b.result.ADLinks.Graph.Edges {
		if e.Kind == KindGuestIs {
			e.Properties["ambiguous"] = len(machines[e.End.Value]) > 1
		}
	}
	for _, sid := range slices.Sorted(maps.Keys(machines)) {
		if ids := machines[sid]; len(ids) > 1 {
			b.warn("%d machines report the name of the computer %s: %s", len(ids), sid, strings.Join(ids, ", "))
		}
	}
}

const hyperVAdministrators = "S-1-5-32-578"

// Groups whose SID is the same everywhere. SharpHound puts the domain in
// front of it to tell the domains apart.
var wellKnownGroups = map[string]bool{
	"S-1-1-0":  true, // Everyone
	"S-1-5-11": true, // Authenticated Users
}

func (b *builder) addAdmins(id string, h model.Host, props map[string]any) {
	link := func(sid string) {
		b.result.ADLinks.Graph.Edges = append(b.result.ADLinks.Graph.Edges, edge(KindAdminOf, sid, id))
	}
	domain := strings.ToUpper(h.Domain)
	if h.DomainController && domain != "" {
		// A domain controller has no local groups. Its group 578 belongs to
		// the domain, and SharpHound already collects the members.
		link(domain + "-" + hyperVAdministrators)
		return
	}
	local := 0
	seen := map[string]bool{}
	for _, p := range h.HyperVAdmins {
		sid := strings.ToUpper(p.SID)
		switch {
		case p.Local:
			local++
			continue
		case sid == "":
			b.warn("%s: no relationship for %s, its SID is unknown", h.Target, p.Name)
			continue
		case wellKnownGroups[sid] && domain != "":
			sid = domain + "-" + sid
		case !strings.HasPrefix(sid, "S-1-5-21-"):
			// Service accounts and similar do not exist in AD.
			b.warn("%s: no relationship for %s, it is not an account of a domain", h.Target, sid)
			continue
		}
		if !seen[sid] {
			seen[sid] = true
			link(sid)
		}
	}
	if h.PartOK(model.PartAdmins) {
		props["localadmincount"] = local
	}
}

const hostSuffix = "-HYPERV"

// hostID returns an empty string for a host that never told its name and was
// not found in AD. A host without a computer SID is identified by its name,
// which is unique only inside one network.
func hostID(h model.Host) string {
	id := cmp.Or(h.ComputerSID, h.Name)
	if id == "" {
		return ""
	}
	// BloodHound does not support colons in IDs.
	return strings.ToUpper(strings.ReplaceAll(id, ":", "_")) + hostSuffix
}

func vmProperties(vm model.VM, hostLabel, environment string) map[string]any {
	props := map[string]any{
		"name":          strings.ToUpper(cmp.Or(vm.Name, vm.ID)) + "@" + hostLabel,
		"environmentid": environment,
		"vmid":          strings.ToUpper(vm.ID),
	}
	set(props, "vmname", vm.Name)
	set(props, "state", vm.State)
	set(props, "replicationmode", vm.ReplicationMode)
	set(props, "configversion", vm.ConfigVersion)
	set(props, "notes", vm.Notes)
	setKnown(props, "generation", vm.Generation)
	setKnown(props, "securebootenabled", vm.SecureBootEnabled)
	setKnown(props, "vtpmenabled", vm.VTPMEnabled)
	setKnown(props, "shieldingrequested", vm.ShieldingRequested)
	setKnown(props, "shielded", vm.Shielded)
	if vm.Guest != nil {
		set(props, "guestfqdn", strings.ToLower(vm.Guest.FQDN))
		set(props, "guestos", vm.Guest.OSName)
		set(props, "guestosversion", vm.Guest.OSVersion)
	}
	return props
}

func set(props map[string]any, name, value string) {
	if value != "" {
		props[name] = value
	}
}

func setKnown[T any](props map[string]any, name string, value *T) {
	if value != nil {
		props[name] = *value
	}
}

func edge(kind, start, end string) Edge {
	return Edge{Kind: kind, Start: Endpoint{"id", start}, End: Endpoint{"id", end}}
}
