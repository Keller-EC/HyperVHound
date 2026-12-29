// Package localgroup reads the members of the Hyper-V Administrators group.
package localgroup

import (
	"context"
	"fmt"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

// The group is found by its SID, the name depends on the Windows language.
const (
	builtinDomain  = "S-1-5-32"
	hyperVAdminRID = 578
)

// Querier runs read-only WQL queries against a single host.
type Querier interface {
	Query(ctx context.Context, namespace, wql string) ([]wmi.Object, error)
}

// Read returns the members of the group. SAMR gives a SID for every member but
// needs TCP port 445 and, by default, an administrator of the host. If it
// fails, the members are read through the existing WMI connection.
//
// WMI has no SID for domain accounts. In that case both the members and an
// error are returned.
func Read(ctx context.Context, samr func(context.Context) ([]model.Principal, error), q Querier) ([]model.Principal, error) {
	members, samrErr := samr(ctx)
	if samrErr == nil {
		return members, nil
	}
	members, err := readWMI(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("SAMR: %w; WMI: %w", samrErr, err)
	}
	var unresolved []string
	for _, m := range members {
		if m.SID == "" {
			unresolved = append(unresolved, m.Name)
		}
	}
	if len(unresolved) > 0 {
		return members, fmt.Errorf("SAMR: %w; WMI does not tell the SID of %s", samrErr, strings.Join(unresolved, ", "))
	}
	return members, nil
}
