package wp

import (
	"net/http"
	"net/url"
	"time"
)

// The sync engine needs the site's time to decide whether a schedule has passed,
// and this computer's clock may be wrong. Each answer's Date header tells how far
// apart the two clocks are, to about a second.

// noteClock records the offset of the site's clock from a quick answer that no
// cache has kept.
func (c *Client) noteClock(u *url.URL, h http.Header, sent, received time.Time) {
	date, err := http.ParseTime(h.Get("Date"))
	if err != nil || h.Get("Age") != "" || received.Sub(sent) > 5*time.Second {
		return
	}
	// Date is cut to the second, so on average it is half a second behind.
	mid := sent.Add(received.Sub(sent) / 2)
	c.clocks.Store(u.Scheme+"://"+u.Host, date.Add(500*time.Millisecond).Sub(mid))
}

// ClockOffset tells how far the clock of the site at restURL is ahead of this
// computer's, as measured on the last suitable answer. It is not part of
// core.WordPress; the sync engine uses it when available.
func (c *Client) ClockOffset(restURL string) (time.Duration, bool) {
	u, err := url.Parse(restURL)
	if err != nil {
		return 0, false
	}
	d, ok := c.clocks.Load(u.Scheme + "://" + u.Host)
	if !ok {
		return 0, false
	}
	return d.(time.Duration), true
}
