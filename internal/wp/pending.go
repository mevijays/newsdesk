package wp

import (
	"context"
	"errors"

	"newsdesk/internal/core"
)

// Placeholders until package F replaces this file.
var errPending = errors.New("not built yet")

func (c *Client) GetMedia(context.Context, core.Credentials, int64) (core.RemoteMedia, error) {
	return core.RemoteMedia{}, errPending
}

func (c *Client) ListMedia(context.Context, core.Credentials, string, int, int) ([]core.RemoteMedia, int, error) {
	return nil, 0, errPending
}

func (c *Client) UserNames(context.Context, core.Credentials, []int64) (map[int64]string, error) {
	return nil, errPending
}
