// Package export validates per-platform post text, builds SRT subtitles and
// assembles the export package folder for a production.
package export

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Platforms are the known platform ids; each maps to export/<id>/.
var Platforms = []string{"youtube-shorts", "instagram", "facebook", "tiktok"}

var maxSeconds = map[string]float64{
	"youtube-shorts": 180,
	"instagram":      180,
	"facebook":       90,
	"tiktok":         600,
}

const maxPostBytes = 64 << 10

// ErrInvalidPost marks a post.json that breaks a platform limit.
var ErrInvalidPost = errors.New("post.json tidak sah")

// KnownPlatform reports whether id is a supported platform.
func KnownPlatform(id string) bool {
	_, ok := maxSeconds[id]
	return ok
}

// MaxSeconds is the longest video the platform accepts, 0 if unknown.
func MaxSeconds(id string) float64 { return maxSeconds[id] }

// Post is the union of the per-platform post.json shapes.
type Post struct {
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Caption     string   `json:"caption,omitempty"`
	Hashtags    []string `json:"hashtags,omitempty"`
}

type youtubePost struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

type captionPost struct {
	Caption  string   `json:"caption"`
	Hashtags []string `json:"hashtags"`
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidPost, fmt.Sprintf(format, a...))
}

// ParsePost decodes and validates post.json for the platform.
func ParsePost(platform string, data []byte) (Post, error) {
	if !KnownPlatform(platform) {
		return Post{}, invalid("platform %q tidak dikenal", platform)
	}
	if len(data) > maxPostBytes {
		return Post{}, invalid("ukuran lebih dari 64 KiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Post
	if platform == "youtube-shorts" {
		var y youtubePost
		if err := decodeStrict(dec, &y); err != nil {
			return Post{}, err
		}
		p = Post{Title: y.Title, Description: y.Description, Tags: y.Tags}
	} else {
		var c captionPost
		if err := decodeStrict(dec, &c); err != nil {
			return Post{}, err
		}
		p = Post{Caption: c.Caption, Hashtags: c.Hashtags}
	}
	if err := Validate(platform, p); err != nil {
		return Post{}, err
	}
	return p, nil
}

func decodeStrict(dec *json.Decoder, v any) error {
	if err := dec.Decode(v); err != nil {
		return invalid("%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid("ada data setelah objek JSON")
	}
	return nil
}

// Validate checks a Post against the platform limits.
func Validate(platform string, p Post) error {
	if platform == "youtube-shorts" {
		return validateYouTube(p)
	}
	if !KnownPlatform(platform) {
		return invalid("platform %q tidak dikenal", platform)
	}
	return validateCaption(platform, p)
}

func validateYouTube(p Post) error {
	n := utf8.RuneCountInString(p.Title)
	if strings.TrimSpace(p.Title) == "" {
		return invalid("title wajib diisi")
	}
	if n > 100 {
		return invalid("title lebih dari 100 karakter")
	}
	if strings.ContainsAny(p.Title, "<>") {
		return invalid("title tidak boleh berisi < atau >")
	}
	if len(p.Description) > 5000 {
		return invalid("description lebih dari 5000 byte")
	}
	if strings.ContainsAny(p.Description, "<>") {
		return invalid("description tidak boleh berisi < atau >")
	}
	total := 0
	for i, t := range p.Tags {
		c := utf8.RuneCountInString(t)
		switch {
		case c == 0:
			return invalid("tags[%d] kosong", i)
		case c > 100:
			return invalid("tags[%d] lebih dari 100 karakter", i)
		case strings.Contains(t, ","):
			return invalid("tags[%d] tidak boleh berisi koma", i)
		}
		total += c
		if i > 0 {
			total++
		}
	}
	if total > 500 {
		return invalid("tags lebih dari 500 karakter")
	}
	return nil
}

func validateCaption(platform string, p Post) error {
	if strings.TrimSpace(p.Caption) == "" {
		return invalid("caption wajib diisi")
	}
	if platform == "instagram" && len(p.Hashtags) > 30 {
		return invalid("hashtags lebih dari 30 untuk instagram")
	}
	for i, h := range p.Hashtags {
		c := utf8.RuneCountInString(h)
		switch {
		case c == 0:
			return invalid("hashtags[%d] kosong", i)
		case c > 100:
			return invalid("hashtags[%d] lebih dari 100 karakter", i)
		case strings.ContainsAny(h, " ,#\t\r\n"):
			return invalid("hashtags[%d] tidak boleh berisi spasi, koma, atau #", i)
		}
	}
	if utf8.RuneCountInString(CaptionText(p)) > 2200 {
		return invalid("caption dan hashtags lebih dari 2200 karakter")
	}
	return nil
}

// CaptionText is caption.txt: caption, blank line, then "#tag" list.
func CaptionText(p Post) string {
	if len(p.Hashtags) == 0 {
		return p.Caption
	}
	tags := make([]string, len(p.Hashtags))
	for i, h := range p.Hashtags {
		tags[i] = "#" + h
	}
	return p.Caption + "\n\n" + strings.Join(tags, " ")
}
