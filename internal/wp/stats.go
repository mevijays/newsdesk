package wp

import (
	"context"
	"errors"

	"newsdesk/internal/core"
)

// Owned by package K (dashboard and site health). Placeholders until built.

func (c *Client) PostFacts(ctx context.Context, cred core.Credentials, q core.FactsQuery) ([]core.PostFact, int, error) {
	return nil, 0, errors.ErrUnsupported
}

func (c *Client) ListPlugins(ctx context.Context, cred core.Credentials) ([]core.SiteComponent, error) {
	return nil, errors.ErrUnsupported
}

func (c *Client) ListThemes(ctx context.Context, cred core.Credentials) ([]core.SiteComponent, error) {
	return nil, errors.ErrUnsupported
}
