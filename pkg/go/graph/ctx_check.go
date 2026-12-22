package graph

import (
	"context"
	"fmt"
)

// ctxCheckInterval is how many steps pass between context checks while building a graph.
const ctxCheckInterval = 1024

// ctxChecker lets the hot loops of graph building notice cancellation cheaply.
// It is not safe for concurrent use; each build creates its own.
type ctxChecker struct {
	ctx   context.Context
	done  <-chan struct{}
	steps uint64
}

func newCtxChecker(ctx context.Context) *ctxChecker {
	if ctx == nil {
		ctx = context.Background()
	}
	return &ctxChecker{ctx: ctx, done: ctx.Done()}
}

// step records one unit of work and, on the first step and then every ctxCheckInterval
// steps, returns a wrapped ctx.Err() if the context is done. A context that can never be
// cancelled (e.g. context.Background()) costs only a nil check.
func (c *ctxChecker) step() error {
	if c.done == nil {
		return nil
	}
	n := c.steps
	c.steps++
	if n&(ctxCheckInterval-1) != 0 {
		return nil
	}
	return c.err()
}

// err reports whether the context is done, regardless of the step count.
func (c *ctxChecker) err() error {
	if c.done == nil {
		return nil
	}
	select {
	case <-c.done:
		return fmt.Errorf("graph build stopped: %w", c.ctx.Err())
	default:
		return nil
	}
}
