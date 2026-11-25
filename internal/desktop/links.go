package desktop

import (
	"net/url"
	"strconv"
)

// IsAppURL reports whether raw is a page of the app's own server:
// http://127.0.0.1:<port>/... or http://localhost:<port>/.... Only these
// stay in the app's window.
func IsAppURL(raw string, port int) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil {
		return false
	}
	h := u.Hostname()
	return (h == "127.0.0.1" || h == "localhost") && u.Port() == strconv.Itoa(port)
}

// IsExternalURL reports whether raw may be handed to the default browser
// or mail app: http(s) with a host, or mailto. Other schemes (file:,
// javascript:, custom app schemes) are never opened outside the app.
func IsExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	}
	return false
}
