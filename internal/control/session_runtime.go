package control

import (
	"context"

	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/session"
)

// SecretPolicy returns this controller's instance secret policy for host
// adapters that mask their own status/error envelopes. A nil controller has
// no policy.
func (c *Controller) SecretPolicy() *secrets.Policy {
	if c == nil {
		return nil
	}
	return c.secretPolicy
}

// secretContext attaches this controller's instance secret policy for session
// event masking. A nil context falls back to Background, never panics.
func (c *Controller) secretContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return secrets.WithPolicy(ctx, c.secretPolicy)
}

func (c *Controller) appendSessionBatch(ctx context.Context, store *session.Session, batch session.Batch) (session.Commit, error) {
	if store == nil {
		return session.Commit{}, session.ErrSessionNotRunning
	}
	ctx = c.secretContext(ctx)
	if err := ctx.Err(); err != nil {
		return session.Commit{}, err
	}
	prepared, err := store.PrepareBatchContext(ctx, batch.OperationID, batch)
	if err != nil {
		return session.Commit{}, err
	}
	_, runtime, exclusive := c.v3Binding()
	if exclusive && runtime != nil && runtime.Session() == store {
		return runtime.CommitPreparedForExecution(c.ExecutionGeneration(), prepared)
	}
	return store.CommitPrepared(prepared)
}
