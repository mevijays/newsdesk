package syncer

import (
	"context"
	"fmt"
	"os"
	"strings"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

// loggingWP shows the posts the engine writes in live tests run with
// SYNCER_LOG=1, with the run's tag shortened. Text is never shown.
type loggingWP struct {
	*wp.Client
	tag string
}

func (l loggingWP) show(s string) string { return strings.ReplaceAll(s, l.tag, "T") }

func (l loggingWP) w(w core.PostWrite) string {
	out := ""
	if w.Slug != nil {
		out += " slug=" + l.show(*w.Slug)
	}
	if w.Status != nil {
		out += " status=" + *w.Status
	}
	if w.Content != nil {
		out += " content"
	}
	if w.Title != nil {
		out += " title"
	}
	return out
}

func (l loggingWP) CreatePost(ctx context.Context, c core.Credentials, w core.PostWrite) (core.RemotePost, error) {
	r, err := l.Client.CreatePost(ctx, c, w)
	fmt.Fprintf(os.Stderr, "create%s -> %d %s %s %v\n", l.w(w), r.ID, l.show(r.Slug), r.Status, err)
	return r, err
}

func (l loggingWP) UpdatePost(ctx context.Context, c core.Credentials, id int64, w core.PostWrite) (core.RemotePost, error) {
	r, err := l.Client.UpdatePost(ctx, c, id, w)
	fmt.Fprintf(os.Stderr, "update %d%s -> %s %s %v\n", id, l.w(w), l.show(r.Slug), r.Status, err)
	return r, err
}

func (l loggingWP) GetPost(ctx context.Context, c core.Credentials, id int64) (core.RemotePost, error) {
	r, err := l.Client.GetPost(ctx, c, id)
	fmt.Fprintf(os.Stderr, "get %d -> %s %s %v\n", id, l.show(r.Slug), r.Status, err)
	return r, err
}
