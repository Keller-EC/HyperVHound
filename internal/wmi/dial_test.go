package wmi

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/auth"
)

// A host that accepts connections and never answers must not hold a worker
// longer than its time limit.
func TestDialStopsWithTheContext(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	port := endpointMapperPort
	defer func() { endpointMapperPort = port }()
	_, endpointMapperPort, _ = net.SplitHostPort(listener.Addr().String())

	if err := Probe(context.Background(), "127.0.0.1", time.Second); err != nil {
		t.Fatal(err)
	}
	timeout, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	canceled, stop := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, stop)
	for name, ctx := range map[string]context.Context{"timeout": timeout, "canceled": canceled} {
		start := time.Now()
		_, err := Dial(ctx, "127.0.0.1", auth.Credentials{Username: `CONTOSO\alice`, Password: "secret"})
		if err == nil || errors.Is(err, ErrLoginFailed) {
			t.Errorf("%s: got %v", name, err)
		}
		if name == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the timeout is not recognizable: %v", err)
		}
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: took %s", name, took)
		}
	}
}
