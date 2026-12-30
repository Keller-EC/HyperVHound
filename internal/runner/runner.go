// Package runner collects hosts and turns every outcome into a status.
package runner

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/hyperv"
	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

// Session is the connection to one host. It belongs to one goroutine: go-msrpc
// can mix up the answers of parallel calls on one connection.
type Session struct {
	Client hyperv.Querier
	// Admins reads the members of Hyper-V Administrators and may return an
	// incomplete list with an error.
	Admins func(ctx context.Context) ([]model.Principal, error)
}

// Runner collects hosts. Dial is called from several goroutines.
type Runner struct {
	Dial        func(ctx context.Context, target string) (Session, error)
	HostTimeout time.Duration
	Workers     int
	Options     hyperv.Options
}

// Result is a host with the time that it took.
type Result struct {
	Host     model.Host
	Duration time.Duration
}

// CollectAll collects the targets and returns the results in the same order.
// It calls done after every host, never twice at once, and done may change the
// host. After ctx is canceled the remaining hosts get StatusCanceled.
func (r Runner) CollectAll(ctx context.Context, targets []string, done func(*Result)) []Result {
	results := make([]Result, len(targets))
	next := make(chan int)
	var mu sync.Mutex
	var workers sync.WaitGroup
	for range min(r.Workers, len(targets)) {
		workers.Go(func() {
			for i := range next {
				start := time.Now()
				host := r.CollectHost(ctx, targets[i])
				mu.Lock()
				results[i] = Result{Host: host, Duration: time.Since(start)}
				done(&results[i])
				mu.Unlock()
			}
		})
	}
	for i := range targets {
		next <- i
	}
	close(next)
	workers.Wait()
	return results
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

	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	session, err := r.Dial(ctx, target)
	if err != nil {
		return fail(err)
	}
	client := session.Client
	defer func() { _ = client.Close(ctx) }()

	inv, err := hyperv.Collect(ctx, client, r.Options)
	if err != nil {
		return fail(err)
	}
	host.Name, host.FQDN, host.Domain, host.DomainController = inv.HostName, inv.FQDN, inv.Domain, inv.DomainController
	host.Parts, host.VMs = inv.Parts, inv.VMs

	// On a domain controller the group belongs to the domain, not to the host,
	// and SharpHound collects its members.
	if !host.DomainController {
		admins := model.Part{Name: model.PartAdmins, Status: model.PartOK}
		host.HyperVAdmins, err = session.Admins(ctx)
		if err != nil {
			admins.Status, admins.Error = model.PartFailed, err.Error()
		}
		host.Parts = append(host.Parts, admins)
	}

	host.Status = model.StatusOK
	host.UpdateStatus()
	return host
}

func statusOf(ctx context.Context, err error) model.HostStatus {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return model.StatusCanceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return model.StatusTimeout
	case errors.Is(err, wmi.ErrUnreachable):
		return model.StatusUnreachable
	case errors.Is(err, wmi.ErrLoginFailed), errors.Is(err, wmi.ErrLoginRefused):
		return model.StatusAuthFailed
	case errors.Is(err, hyperv.ErrNoRights), errors.Is(err, wmi.ErrAccessDenied):
		return model.StatusNoRights
	case errors.Is(err, wmi.ErrNamespaceNotFound):
		return model.StatusNotHyperV
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		// One call took too long, while the host still had time left.
		return model.StatusTimeout
	}
	return model.StatusError
}
