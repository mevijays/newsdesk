package wp

import (
	"context"
	"errors"
	"time"

	"newsdesk/internal/core"
)

// Owned by package I (companion plugin). Placeholders until built.

func (c *Client) CompanionSite(ctx context.Context, cred core.Credentials) (core.CompanionSite, error) {
	return core.CompanionSite{}, errors.ErrUnsupported
}

func (c *Client) CompanionUsers(ctx context.Context, cred core.Credentials) ([]core.SiteUser, error) {
	return nil, errors.ErrUnsupported
}

func (c *Client) GetPostLock(ctx context.Context, cred core.Credentials, postID int64) (core.PostLock, error) {
	return core.PostLock{}, errors.ErrUnsupported
}

func (c *Client) TakePostLock(ctx context.Context, cred core.Credentials, postID int64) (core.PostLock, error) {
	return core.PostLock{}, errors.ErrUnsupported
}

func (c *Client) ListNotes(ctx context.Context, cred core.Credentials, since time.Time) ([]core.RemoteNote, error) {
	return nil, errors.ErrUnsupported
}

func (c *Client) AddNote(ctx context.Context, cred core.Credentials, postID int64, kind, body string) (core.RemoteNote, error) {
	return core.RemoteNote{}, errors.ErrUnsupported
}
