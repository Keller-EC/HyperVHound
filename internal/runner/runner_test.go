package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/hyperv"
	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

type fakeQuerier struct {
	query  func(ctx context.Context, wql string) ([]wmi.Object, error)
	closed bool
}

func (f *fakeQuerier) Query(ctx context.Context, _, wql string) ([]wmi.Object, error) {
	return f.query(ctx, wql)
}

func (f *fakeQuerier) Close(context.Context) error {
	f.closed = true
	return nil
}

func TestCollectHostStatus(t *testing.T) {
	vmms := []wmi.Object{{"Name": "vmms", "DomainRole": uint16(3)}}
	answer := func(rows []wmi.Object, err error) func(context.Context, string) ([]wmi.Object, error) {
		return func(context.Context, string) ([]wmi.Object, error) { return rows, err }
	}
	tests := []struct {
		name  string
		dial  error
		query func(context.Context, string) ([]wmi.Object, error)
		want  model.HostStatus
	}{
		{"ok", nil, answer(vmms, nil), model.StatusOK},
		{"hidden objects", nil, answer(nil, nil), model.StatusNoRights},
		{"denied by WMI", nil, answer(nil, fmt.Errorf("open: %w", wmi.ErrAccessDenied)), model.StatusNoRights},
		{"denied by DCOM", wmi.ErrAccessDenied, nil, model.StatusNoRights},
		{"no role", nil, answer(nil, wmi.ErrNamespaceNotFound), model.StatusNotHyperV},
		{"down", wmi.ErrUnreachable, nil, model.StatusUnreachable},
		{"bad password", wmi.ErrLoginFailed, nil, model.StatusAuthFailed},
		{"other", errors.New("broken pipe"), nil, model.StatusError},
		{"slow", nil, func(ctx context.Context, _ string) ([]wmi.Object, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, model.StatusTimeout},
		{"part failed", nil, func(_ context.Context, wql string) ([]wmi.Object, error) {
			if strings.Contains(wql, "Kvp") {
				return nil, errors.New("connection reset")
			}
			return vmms, nil
		}, model.StatusPartial},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeQuerier{query: tt.query}
			noAdmins := func(context.Context, string, hyperv.Querier) ([]model.Principal, error) { return nil, nil }
			r := Runner{HostTimeout: 100 * time.Millisecond, Admins: noAdmins, Dial: func(context.Context, string) (hyperv.Querier, error) {
				if tt.dial != nil {
					return nil, tt.dial
				}
				return client, nil
			}}
			host := r.CollectHost(context.Background(), "HV01")
			if host.Status != tt.want || host.Target != "HV01" {
				t.Errorf("got %+v, want status %s", host, tt.want)
			}
			failed := tt.want != model.StatusOK && tt.want != model.StatusPartial
			if failed == (host.Error == "") {
				t.Errorf("status %s with error %q", host.Status, host.Error)
			}
			if tt.dial == nil && !client.closed {
				t.Error("the connection was not closed")
			}
		})
	}
}

func TestCollectHostKeepsIncompleteAdmins(t *testing.T) {
	client := &fakeQuerier{query: func(context.Context, string) ([]wmi.Object, error) {
		return []wmi.Object{{"Name": "vmms", "DomainRole": uint16(3)}}, nil
	}}
	r := Runner{
		HostTimeout: time.Second,
		Dial:        func(context.Context, string) (hyperv.Querier, error) { return client, nil },
		Admins: func(context.Context, string, hyperv.Querier) ([]model.Principal, error) {
			return []model.Principal{{Name: `CONTOSO\alice`}}, errors.New("no SID")
		},
	}
	host := r.CollectHost(context.Background(), "HV01")
	if host.Status != model.StatusPartial || len(host.HyperVAdmins) != 1 || host.PartOK(model.PartAdmins) {
		t.Errorf("got %+v", host)
	}
}

func TestCollectHostSkipsAdminsOfDomainController(t *testing.T) {
	client := &fakeQuerier{query: func(context.Context, string) ([]wmi.Object, error) {
		return []wmi.Object{{"Name": "vmms", "Domain": "contoso.local", "DomainRole": uint16(5)}}, nil
	}}
	r := Runner{
		HostTimeout: time.Second,
		Dial:        func(context.Context, string) (hyperv.Querier, error) { return client, nil },
		Admins: func(context.Context, string, hyperv.Querier) ([]model.Principal, error) {
			t.Error("the group of the domain was read")
			return nil, nil
		},
	}
	if host := r.CollectHost(context.Background(), "DC01"); host.Status != model.StatusOK || !host.DomainController {
		t.Errorf("got %+v", host)
	}
}
