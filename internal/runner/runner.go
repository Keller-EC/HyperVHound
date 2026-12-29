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

// Runner collects hosts with the given connection function.
type Runner struct {
	Dial        func(ctx context.Context, target string) (hyperv.Querier, error)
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
	host.Name, host.Parts, host.VMs = inv.HostName, inv.Parts, inv.VMs
	host.Status = model.StatusOK
	for _, p := range inv.Parts {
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
