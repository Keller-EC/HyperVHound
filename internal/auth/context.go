package auth

import "context"

type callContext struct {
	context.Context
	security context.Context
}

// WithDeadline returns a context with the deadline and cancellation of ctx and
// the login state of security, because go-msrpc looks for that state in the
// context of every call.
func WithDeadline(ctx, security context.Context) context.Context {
	return callContext{ctx, security}
}

func (c callContext) Value(key any) any {
	if v := c.security.Value(key); v != nil {
		return v
	}
	return c.Context.Value(key)
}
