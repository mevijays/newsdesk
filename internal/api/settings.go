package api

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) error {
	settings, err := s.Store.GetSettings(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, settings)
}

func (s *server) patchSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Theme               *string `json:"theme"`
		MissedSchedule      *string `json:"missedSchedule"`
		CheckWordPressOrg   *bool   `json:"checkWordPressOrg"`
		StartAtLogin        *bool   `json:"startAtLogin"`
		AIBaseURL           *string `json:"aiBaseUrl"`
		AIModel             *string `json:"aiModel"`
		AutosaveHistoryDays *int    `json:"autosaveHistoryDays"`
		CheckUpdates        *bool   `json:"checkUpdates"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Theme != nil && *in.Theme != "system" && *in.Theme != "light" && *in.Theme != "dark" {
		return invalid("The theme must be system, light or dark.")
	}
	if in.MissedSchedule != nil && *in.MissedSchedule != "ask" && *in.MissedSchedule != "publish" {
		return invalid("Missed schedule must be ask or publish.")
	}
	if in.AIBaseURL != nil {
		u, err := cleanAIBaseURL(*in.AIBaseURL)
		if err != nil {
			return err
		}
		in.AIBaseURL = &u
	}
	if in.AIModel != nil {
		*in.AIModel = strings.TrimSpace(*in.AIModel)
		if len(*in.AIModel) > 200 {
			return invalid("The AI model name is too long.")
		}
	}
	if d := in.AutosaveHistoryDays; d != nil && (*d < 1 || *d > 3650) {
		return invalid("Autosave history must be between 1 and 3650 days.")
	}

	s.data.Lock()
	defer s.data.Unlock()
	ctx := context.WithoutCancel(r.Context())
	settings, err := s.Store.GetSettings(ctx)
	if err != nil {
		return err
	}
	set(&settings.Theme, in.Theme)
	set(&settings.MissedSchedule, in.MissedSchedule)
	set(&settings.CheckWordPressOrg, in.CheckWordPressOrg)
	set(&settings.AIBaseURL, in.AIBaseURL)
	set(&settings.AIModel, in.AIModel)
	set(&settings.AutosaveHistoryDays, in.AutosaveHistoryDays)
	set(&settings.CheckUpdates, in.CheckUpdates)
	loginChanged := in.StartAtLogin != nil && *in.StartAtLogin != settings.StartAtLogin && s.SetStartAtLogin != nil
	set(&settings.StartAtLogin, in.StartAtLogin)
	if loginChanged {
		if err := s.SetStartAtLogin(settings.StartAtLogin); err != nil {
			s.Log.Error("start at login", "err", err)
			return &apiError{http.StatusUnprocessableEntity, "invalid", "Start at login could not be changed: " + err.Error(), nil}
		}
	}
	if err := s.Store.SaveSettings(ctx, settings); err != nil {
		if loginChanged {
			s.SetStartAtLogin(!settings.StartAtLogin)
		}
		return err
	}
	return writeJSON(w, http.StatusOK, settings)
}

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// cleanAIBaseURL keeps stories and the AI key off the open internet in plain text.
func cleanAIBaseURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || len(raw) > 500 {
		return "", invalid("Enter the full AI address, such as https://host/v1.")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", invalid("The port in the AI address is not valid.")
		}
	}
	if u.User != nil {
		return "", invalid("The AI address must not contain a user name or password.")
	}
	if strings.ContainsAny(raw, "?#") {
		return "", invalid("The AI address must not contain ? or #.")
	}
	if u.Scheme == "http" && !privateHost(u.Hostname()) {
		return "", invalid("The AI address must start with https://. Plain http is only allowed for this computer and private network addresses such as 192.168.1.20.")
	}
	return raw, nil
}

// privateHost judges the name alone. Resolving it would need the network, and
// the answer could change later.
func privateHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate()
	}
	host = "." + strings.ToLower(strings.TrimSuffix(host, "."))
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa"} { // reserved, never public
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
