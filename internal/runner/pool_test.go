package runner

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

func goodSession() Session {
	return Session{Admins: noAdmins, Client: &fakeQuerier{query: func(context.Context, string) ([]wmi.Object, error) {
		return []wmi.Object{{"Name": "vmms", "DomainRole": uint16(3)}}, nil
	}}}
}

func TestCollectAllMixesHosts(t *testing.T) {
	var active, peak atomic.Int32
	r := Runner{Workers: 4, HostTimeout: 100 * time.Millisecond, Dial: func(ctx context.Context, target string) (Session, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		switch target[:2] {
		case "ok":
			return goodSession(), nil
		case "sl":
			<-ctx.Done()
			return Session{}, ctx.Err()
		case "de":
			return Session{}, wmi.ErrUnreachable
		case "no":
			return Session{}, wmi.ErrAccessDenied
		}
		return Session{Admins: noAdmins, Client: &fakeQuerier{query: func(context.Context, string) ([]wmi.Object, error) {
			return nil, wmi.ErrNamespaceNotFound
		}}}, nil
	}}
	want := map[string]model.HostStatus{
		"ok": model.StatusOK, "sl": model.StatusTimeout, "de": model.StatusUnreachable, "no": model.StatusNoRights, "wo": model.StatusNotHyperV,
	}
	var targets []string
	for i := range 8 {
		for kind := range want {
			targets = append(targets, fmt.Sprint(kind, i))
		}
	}

	start := time.Now()
	calls := 0 // no lock on purpose: the race detector checks the promise of done
	results := r.CollectAll(context.Background(), targets, func(res *Result) { calls++; res.Host.FQDN = "seen" })
	// 8 slow hosts, 4 at a time, 100 ms each, and a lot of room for a busy CI.
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %s", took)
	}
	if calls != len(targets) || peak.Load() > 4 || peak.Load() < 2 {
		t.Errorf("calls = %d, parallel = %d", calls, peak.Load())
	}
	for i, res := range results {
		if h := res.Host; h.Target != targets[i] || h.Status != want[h.Target[:2]] || h.FQDN != "seen" || res.Duration <= 0 {
			t.Errorf("result %d of %s: %+v", i, targets[i], res)
		}
	}
}

func TestCollectAllStopsAndKeepsResults(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := Runner{Workers: 2, HostTimeout: time.Minute, Dial: func(ctx context.Context, target string) (Session, error) {
		if target == "first" {
			return goodSession(), nil
		}
		<-ctx.Done()
		return Session{}, fmt.Errorf("log in: %w", ctx.Err())
	}}
	results := r.CollectAll(ctx, []string{"first", "slow1", "slow2", "waiting1", "waiting2"}, func(res *Result) {
		if res.Host.Target == "first" {
			cancel()
		}
	})
	for i, res := range results {
		want := model.StatusCanceled
		if i == 0 {
			want = model.StatusOK
		}
		if res.Host.Status != want {
			t.Errorf("%s: got %s, want %s", res.Host.Target, res.Host.Status, want)
		}
	}
}

func runGate(g *Gate, hosts int, login func(host int) error) []error {
	errs := make([]error, hosts)
	var wg sync.WaitGroup
	for i := range hosts {
		wg.Go(func() { errs[i] = g.Login(context.Background(), func() error { return login(i) }) })
	}
	wg.Wait()
	return errs
}

func TestGateTriesWrongPasswordOnce(t *testing.T) {
	var attempts atomic.Int32
	errs := runGate(NewGate(false), 20, func(int) error {
		attempts.Add(1)
		time.Sleep(5 * time.Millisecond)
		return fmt.Errorf("log in: %w", wmi.ErrLoginFailed)
	})
	if attempts.Load() != 1 {
		t.Errorf("%d logins with a wrong password", attempts.Load())
	}
	for _, err := range errs {
		if !errors.Is(err, wmi.ErrLoginFailed) {
			t.Errorf("got %v", err)
		}
	}
}

func TestGateOpensAfterTheFirstSuccess(t *testing.T) {
	for name, first := range map[string]error{"accepted": nil, "accepted without rights": wmi.ErrAccessDenied} {
		g := NewGate(false)
		_ = g.Login(context.Background(), func() error { return errors.New("connection reset") })
		_ = g.Login(context.Background(), func() error { return wmi.ErrLoginRefused })
		_ = g.Login(context.Background(), func() error { return first })
		// All logins have to be inside at the same time to finish.
		var inside sync.WaitGroup
		inside.Add(5)
		runGate(g, 5, func(int) error { inside.Done(); inside.Wait(); return nil })
		// A failure of one host after a success says nothing about the password.
		_ = g.Login(context.Background(), func() error { return wmi.ErrLoginFailed })
		if err := g.Login(context.Background(), func() error { return nil }); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGateRespectsTheTimeout(t *testing.T) {
	g := NewGate(false)
	release := make(chan struct{})
	entered := make(chan struct{})
	go func() {
		_ = g.Login(context.Background(), func() error { close(entered); <-release; return nil })
	}()
	<-entered
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := g.Login(ctx, func() error { t.Error("logged in out of turn"); return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}
