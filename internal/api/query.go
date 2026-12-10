package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"newsdesk/internal/core"
)

// query returns the query string after checking that it holds only the given
// names, each once, except names written with a trailing "*", which may repeat.
func query(r *http.Request, names ...string) (url.Values, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, invalid("The address is not valid.")
	}
	for name, values := range q {
		switch {
		case contains(names, name+"*"):
		case !contains(names, name):
			return nil, invalid("Unknown parameter " + strconv.Quote(name) + ".")
		case len(values) > 1:
			return nil, invalid("The parameter " + strconv.Quote(name) + " may be given only once.")
		}
	}
	return q, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// number reads an optional whole number between low and high.
func number(q url.Values, name string, low, high, otherwise int) (int, error) {
	v := q.Get(name)
	if v == "" {
		return otherwise, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < low || n > high {
		return 0, invalid("The parameter " + strconv.Quote(name) + " must be a whole number from " + strconv.Itoa(low) + " to " + strconv.Itoa(high) + ".")
	}
	return n, nil
}

// search reads the search words.
func search(q url.Values) (string, error) {
	s := strings.TrimSpace(q.Get("search"))
	if utf8.RuneCountInString(s) > 200 {
		return "", invalid("The search can have at most 200 characters.")
	}
	return s, nil
}

// pathID reads a positive number from the path, such as a WordPress ID.
func pathID(r *http.Request, name string) (int64, error) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || n <= 0 {
		return 0, core.ErrNotFound
	}
	return n, nil
}
