// Package fetch takes reference videos from YouTube, TikTok and Instagram
// with yt-dlp: metadata, captions, audio and video. It also finds yt-dlp
// and ffmpeg, installs a managed yt-dlp, and turns captions into a
// transcript.
package fetch

import (
	"errors"
	"net/url"
	"strings"
)

// ErrBadURL is a link that is not from an accepted host.
var ErrBadURL = errors.New("tautan harus dari YouTube, TikTok, atau Instagram")

// allowedHosts are the exact hosts a link may have.
var allowedHosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true, "youtu.be": true,
	"tiktok.com": true, "www.tiktok.com": true, "m.tiktok.com": true, "vm.tiktok.com": true, "vt.tiktok.com": true,
	"instagram.com": true, "www.instagram.com": true,
}

// AllowedURL checks that raw is an http(s) link whose host is exactly one
// of the accepted YouTube, TikTok or Instagram hosts, with no user info or
// port, and returns it tidied (spaces trimmed, scheme and host lower case).
// Anything else is ErrBadURL.
func AllowedURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, " \t\r\n\x00") {
		return "", ErrBadURL
	}
	u, err := url.Parse(s)
	if err != nil || u.Opaque != "" || u.User != nil || u.Port() != "" {
		return "", ErrBadURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", ErrBadURL
	}
	host := strings.ToLower(u.Host)
	if !allowedHosts[host] {
		return "", ErrBadURL
	}
	u.Host = host
	return u.String(), nil
}
