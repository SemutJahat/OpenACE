// Package masterdata holds the pure rules behind Master Data and brand
// personas: source keys, style signatures, the visual taxonomy and the
// persona identity.
package masterdata

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"openace/internal/tools/fetch"
)

// Source is where a reference video came from.
type Source struct{ URL, Platform, Creator, Title string }

var (
	ytIDRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	ttIDRe     = regexp.MustCompile(`^\d+$`)
	igCodeRe   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	sha256Re   = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	errBadMeta = errors.New("meta.json tidak dikenali")
)

// SourceKeyFromURL turns an accepted video link into its source key. Short
// links that need a redirect (vm./vt.tiktok.com) do not resolve.
func SourceKeyFromURL(raw string) (string, bool) {
	clean, err := fetch.AllowedURL(raw)
	if err != nil {
		return "", false
	}
	u, err := url.Parse(clean)
	if err != nil {
		return "", false
	}
	host := strings.TrimPrefix(strings.TrimPrefix(u.Host, "www."), "m.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch host {
	case "youtube.com":
		if len(parts) == 1 && parts[0] == "watch" {
			return ytKey(u.Query().Get("v"))
		}
		if len(parts) == 2 && parts[0] == "shorts" {
			return ytKey(parts[1])
		}
	case "youtu.be":
		if len(parts) == 1 {
			return ytKey(parts[0])
		}
	case "tiktok.com":
		if len(parts) == 3 && strings.HasPrefix(parts[0], "@") && parts[1] == "video" && ttIDRe.MatchString(parts[2]) {
			return "tiktok:" + parts[2], true
		}
	case "instagram.com":
		if len(parts) == 2 && (parts[0] == "reel" || parts[0] == "reels" || parts[0] == "p") && igCodeRe.MatchString(parts[1]) {
			return "instagram:" + parts[1], true
		}
	}
	return "", false
}

func ytKey(id string) (string, bool) {
	if !ytIDRe.MatchString(id) {
		return "", false
	}
	return "youtube:" + id, true
}

// SourceKeyFromMeta reads a video's meta.json (yt-dlp or upload) and gives
// its source key and origin.
func SourceKeyFromMeta(data []byte) (string, Source, error) {
	var m struct {
		Platform   string `json:"platform"`
		ID         string `json:"id"`
		WebpageURL string `json:"webpageUrl"`
		URL        string `json:"url"`
		Creator    string `json:"creator"`
		Title      string `json:"title"`
		Origin     string `json:"origin"`
		SHA256     string `json:"sha256"`
		FileName   string `json:"fileName"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return "", Source{}, errBadMeta
	}
	if m.Origin == "upload" {
		if !sha256Re.MatchString(m.SHA256) {
			return "", Source{}, errBadMeta
		}
		return "upload:" + strings.ToLower(m.SHA256), Source{Platform: "upload", Title: m.FileName}, nil
	}
	platform := strings.ToLower(strings.TrimSpace(m.Platform))
	if platform == "" || strings.TrimSpace(m.ID) == "" {
		return "", Source{}, errBadMeta
	}
	link := m.WebpageURL
	if link == "" {
		link = m.URL
	}
	return platform + ":" + m.ID, Source{URL: link, Platform: platform, Creator: m.Creator, Title: m.Title}, nil
}
