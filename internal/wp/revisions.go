package wp

import (
	"context"
	"errors"

	"newsdesk/internal/core"
)

// Owned by package J (approval). Placeholder until built.

func (c *Client) ListRevisions(ctx context.Context, cred core.Credentials, postID int64) ([]core.RemoteRevision, error) {
	return nil, errors.ErrUnsupported
}
