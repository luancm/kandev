//go:build !linux

package workerdomain

import "context"

func Prepare(context.Context, []string) (Launch, error) { return nil, errUnconfirmed }
