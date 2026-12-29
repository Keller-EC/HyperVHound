package auth

import (
	"context"
	"testing"
	"time"
)

func TestWithDeadlineKeepsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	security := Credentials{Username: `CONTOSO\alice`}.SecurityContext()
	child, stop := context.WithTimeout(WithDeadline(ctx, security), time.Hour)
	defer stop()
	cancel()
	select {
	case <-child.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("canceling the caller did not cancel the call")
	}
}
