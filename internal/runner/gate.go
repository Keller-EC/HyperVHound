package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

// ErrPasswordRejected means that no login was attempted, because another host
// has already rejected the password.
var ErrPasswordRejected = fmt.Errorf("%w: not tried, another host rejected the password", wmi.ErrLoginFailed)

// Gate protects an account from a lockout. Ten parallel logins with a wrong
// password are enough to lock it in many domains, so logins go through one by
// one until a host accepts the password. After a rejection nobody else tries.
type Gate struct {
	turn               chan struct{}
	accepted, rejected bool
}

// NewGate returns a gate. It is open from the start if the password is known
// to be right.
func NewGate(accepted bool) *Gate {
	return &Gate{turn: make(chan struct{}, 1), accepted: accepted}
}

// Login runs the function when it is its turn.
func (g *Gate) Login(ctx context.Context, login func() error) error {
	select {
	case g.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if g.accepted {
		<-g.turn
		return login()
	}
	defer func() { <-g.turn }()
	if g.rejected {
		return ErrPasswordRejected
	}
	err := login()
	switch {
	case err == nil, errors.Is(err, wmi.ErrAccessDenied):
		// Access is denied only after a successful login.
		g.accepted = true
	case errors.Is(err, wmi.ErrLoginFailed):
		g.rejected = true
	}
	return err
}
