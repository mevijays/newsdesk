package wp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestApprovalBlocked(t *testing.T) {
	// Like a Caddy or ModSecurity rule against local addresses in links. The
	// login page is hidden, as some security plugins do, so only the first answer may count.
	firewall := func(refuseAll bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch {
			case refuseAll, strings.Contains(r.URL.RawQuery, "127.0.0.1"):
				w.WriteHeader(http.StatusForbidden)
			case r.URL.Path == "/wp-admin/authorize-application.php":
				http.Redirect(w, r, "/wp-login.php", http.StatusFound)
			default:
				http.NotFound(w, r)
			}
		}
	}
	c := New(Options{UserAgent: "test"})
	link := func(base string) (string, string) {
		plain := base + "/wp-admin/authorize-application.php?app_name=NewsDesk"
		return plain + "&success_url=http%3A%2F%2F127.0.0.1%3A47615%2Fconnect%2Fcallback%2Fx", plain
	}

	blocking := httptest.NewServer(firewall(false))
	defer blocking.Close()
	if l, p := link(blocking.URL); !c.ApprovalBlocked(t.Context(), l, p) {
		t.Fatal("not seen as blocked")
	}
	if _, p := link(blocking.URL); c.ApprovalBlocked(t.Context(), p, p) {
		t.Fatal("a link without a callback is never blocked")
	}

	everything := httptest.NewServer(firewall(true))
	defer everything.Close()
	if l, p := link(everything.URL); c.ApprovalBlocked(t.Context(), l, p) {
		t.Fatal("a site that refuses every link is not a reason to paste")
	}

	gone := httptest.NewServer(nil)
	gone.Close()
	if l, p := link(gone.URL); c.ApprovalBlocked(t.Context(), l, p) {
		t.Fatal("a network failure is not a block")
	}
}
