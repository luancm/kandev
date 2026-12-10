package workerdomain

import (
	"context"
	"errors"
	"os/exec"

	"github.com/kandev/kandev/internal/agentctl/types"
)

// Boundary identifies retained kernel objects and both unit invocations.
type Boundary = types.WriterBoundary

var errUnconfirmed = errors.New("protected worker domain is unconfirmed")

// Launch is owned by a single process manager. The manager serializes start and
// configuration and closes and drains start admission before calling Stop.
type Launch interface {
	Command() (*exec.Cmd, error)
	Bind(context.Context) (Boundary, error)
	Stop(context.Context, Boundary) error
	Release(context.Context) error
}
