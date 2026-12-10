package workerdomain

import (
	"context"
	"errors"
	"os/exec"
)

// Prepare reserves and pins an empty slice before the provider may start.
// The supplied argv is the launcher's already qualified, sandboxed command.
func Prepare(ctx context.Context, args []string) (Launch, error) {
	if len(args) == 0 {
		return nil, errUnconfirmed
	}
	d, err := reserve(ctx)
	if err != nil {
		return nil, err
	}
	return &launch{domain: d, args: append([]string(nil), args...)}, nil
}

type launch struct {
	*domain
	args   []string
	issued bool
}

func (l *launch) Command() (*exec.Cmd, error) {
	if l.issued || l.stopped || l.events == nil {
		return nil, errUnconfirmed
	}
	l.issued = true
	return l.command(l.args), nil
}

func (l *launch) Bind(ctx context.Context) (Boundary, error) {
	if !l.issued || l.stopped || l.identity.ServiceInvocation != "" {
		return Boundary{}, errUnconfirmed
	}
	if err := l.bind(ctx); err != nil {
		return Boundary{}, err
	}
	return l.identity, nil
}

func (l *launch) Stop(ctx context.Context, identity Boundary) error {
	return l.stop(ctx, identity)
}

// Release runs only after a confirmed stop or if no start was ever issued.
func (l *launch) Release(ctx context.Context) error {
	if l.issued && !l.stopped {
		return errUnconfirmed
	}
	if l.events == nil {
		return nil
	}
	p, err := properties(ctx, l.slice)
	if err != nil {
		return err
	}
	if p["InvocationID"] != l.identity.SliceInvocation {
		return errUnconfirmed
	}
	live, err := l.populated()
	if err != nil || live {
		return errors.Join(errUnconfirmed, err)
	}
	if err = unitAction(ctx, "stop", l.slice); err != nil {
		return err
	}
	l.closeFiles()
	return nil
}
