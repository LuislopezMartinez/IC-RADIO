package civ

import (
	"context"
	"errors"
)

type exchange struct {
	ctx   context.Context
	data  []byte
	reply chan []byte
}

// Exchange queues a bridge request through the same serial owner as polling.
func (s *Session) Exchange(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("orden CI-V vacía")
	}
	request := exchange{ctx, append([]byte(nil), data...), make(chan []byte, 1)}
	select {
	case s.exchange <- request:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.done:
		return nil, errors.New("puerto CI-V cerrado")
	}
	select {
	case reply := <-request.reply:
		return reply, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.done:
		return nil, errors.New("puerto CI-V cerrado")
	}
}
