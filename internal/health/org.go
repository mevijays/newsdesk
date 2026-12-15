package health

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"newsdesk/internal/core"
)

// The wordpress.org update checks. Only names of plugin files and themes and
// their versions are sent: no site address, no locale, nothing else that
// WordPress itself would send. Used only when Settings.CheckWordPressOrg is on.

const maxOrgAnswer = 8 << 20

// orgCoreUpdate returns the newer WordPress version on offer, or "".
func (s *Service) orgCoreUpdate(ctx context.Context, version string) (string, error) {
	var out struct {
		Offers []struct {
			Response string `json:"response"`
			Current  string `json:"current"`
		} `json:"offers"`
	}
	if err := s.orgCall(ctx, http.MethodGet, "/core/version-check/1.7/?"+url.Values{"version": {version}}.Encode(), nil, &out); err != nil {
		return "", err
	}
	for _, o := range out.Offers {
		if o.Response == "upgrade" && newer(o.Current, version) {
			return o.Current, nil
		}
	}
	return "", nil
}

// orgUpdates asks about plugins or themes, by the key wordpress.org uses: the
// plugin's main file ("akismet/akismet.php") or the theme's folder. It returns
// the newer version of each key wordpress.org knows, "" when it is current.
// Keys missing from the answer are not on wordpress.org.
func (s *Service) orgUpdates(ctx context.Context, kind string, versions map[string]string) (map[string]string, error) {
	if len(versions) == 0 {
		return map[string]string{}, nil
	}
	items := map[string]map[string]string{}
	for k, v := range versions {
		items[k] = map[string]string{"Version": v}
	}
	payload := map[string]any{kind: items}
	if kind == "plugins" {
		payload["active"] = []string{}
	}
	list, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	form := url.Values{kind: {string(list)}, "translations": {"[]"}, "locale": {"[]"}, "all": {"true"}}
	var out map[string]json.RawMessage
	if err := s.orgCall(ctx, http.MethodPost, "/"+kind+"/update-check/1.1/", form, &out); err != nil {
		return nil, err
	}
	found := map[string]string{}
	for _, part := range []string{"no_update", kind} { // an update wins
		var m map[string]struct {
			NewVersion string `json:"new_version"`
		}
		_ = json.Unmarshal(out[part], &m) // PHP sends [] for an empty map
		for k, v := range m {
			if _, asked := versions[k]; !asked {
				continue
			}
			found[k] = ""
			if part == kind && newer(v.NewVersion, versions[k]) {
				found[k] = v.NewVersion
			}
		}
	}
	return found, nil
}

// orgThemeAuthors returns the author names wordpress.org gives for a theme, made
// comparable with sameName: the Author line of the theme, and the account that
// publishes it.
func (s *Service) orgThemeAuthors(ctx context.Context, slug string) ([]string, error) {
	var out struct {
		Author struct {
			Author      string `json:"author"`
			DisplayName string `json:"display_name"`
		} `json:"author"`
	}
	q := url.Values{"action": {"theme_information"}, "request[slug]": {slug}, "request[fields][extended_author]": {"true"},
		"request[fields][sections]": {"false"}, "request[fields][description]": {"false"}, "request[fields][tags]": {"false"}}
	if err := s.orgCall(ctx, http.MethodGet, "/themes/info/1.2/?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	var names []string
	for _, n := range []string{out.Author.Author, out.Author.DisplayName} {
		if n = sameName(stripTags(n)); n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

var tagPattern = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return html.UnescapeString(tagPattern.ReplaceAllString(s, " ")) }

func (s *Service) orgCall(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.d.OrgURL, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "NewsDesk/"+core.Version)
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := s.d.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("wordpress.org answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOrgAnswer))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// pluginFile turns the REST name of a plugin ("akismet/akismet", "hello") into
// its main file, which wordpress.org uses.
func pluginFile(slug string) string {
	if strings.HasSuffix(slug, ".php") {
		return slug
	}
	return slug + ".php"
}

// newer reports whether version a is later than b, comparing numbers part by
// part, so that 6.10 is later than 6.9. A pre-release is earlier than its release.
func newer(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	an, apre, _ := strings.Cut(a, "-")
	bn, bpre, _ := strings.Cut(b, "-")
	ap, bp := strings.Split(an, "."), strings.Split(bn, ".")
	for i := range max(len(ap), len(bp)) {
		x, y := part(ap, i), part(bp, i)
		if x != y {
			return x > y
		}
	}
	return apre == "" && bpre != ""
}

func part(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimLeft(parts[i], "v"))
	return n
}
