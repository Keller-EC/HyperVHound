// Package runner collects hosts and turns every outcome into a status.
package runner

import (
	"context"
	"errors"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/hyperv"
	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

// Runner collects hosts with the given functions. Admins reads the members of
// Hyper-V Administrators and may return an incomplete list with an error.
type Runner struct {
	Dial        func(ctx context.Context, target string) (hyperv.Querier, error)
	Admins      func(ctx context.Context, target string, client hyperv.Querier) ([]model.Principal, error)
	HostTimeout time.Duration
}

// CollectHost always returns a host. Problems are in its status and error.
func (r Runner) CollectHost(ctx context.Context, target string) model.Host {
	ctx, cancel := context.WithTimeout(ctx, r.HostTimeout)
	defer cancel()

	host := model.Host{Target: target}
	fail := func(err error) model.Host {
		host.Status, host.Error = statusOf(ctx, err), err.Error()
		return host
	}

	client, err := r.Dial(ctx, target)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = client.Close(ctx) }()

	inv, err := hyperv.Collect(ctx, client)
	if err != nil {
		return fail(err)
	}
	host.Name, host.FQDN, host.Domain, host.DomainController = inv.HostName, inv.FQDN, inv.Domain, inv.DomainController
	host.Parts, host.VMs = inv.Parts, inv.VMs

	// On a domain controller the group belongs to the domain, not to the host,
	// and SharpHound collects its members.
	if !host.DomainController {
		admins := model.Part{Name: model.PartAdmins, Status: model.PartOK}
		host.HyperVAdmins, err = r.Admins(ctx, target, client)
		if err != nil {
			admins.Status, admins.Error = model.PartFailed, err.Error()
		}
		host.Parts = append(host.Parts, admins)
	}

	host.Status = model.StatusOK
	for _, p := range host.Parts {
		if p.Status == model.PartFailed {
			host.Status = model.StatusPartial
		}
	}
	return host
}

func statusOf(ctx context.Context, err error) model.HostStatus {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return model.StatusTimeout
	case errors.Is(err, wmi.ErrUnreachable):
		return model.StatusUnreachable
	case errors.Is(err, wmi.ErrLoginFailed):
		return model.StatusAuthFailed
	case errors.Is(err, hyperv.ErrNoRights), errors.Is(err, wmi.ErrAccessDenied):
		return model.StatusNoRights
	case errors.Is(err, wmi.ErrNamespaceNotFound):
		return model.StatusNotHyperV
	}
	return model.StatusError
}
