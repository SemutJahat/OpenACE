// Package mdseed adds the built-in visual styles to Master Data.
package mdseed

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"openace/internal/masterdata"
	"openace/internal/store"
)

// SettingKey marks that the mg-styles-15 styles were offered to this database.
const SettingKey = "seed.visual.mg-styles-15"

const (
	dir    = "mg-styles-15"
	family = "Motion Graphics"
)

//go:embed mg-styles-15
var content embed.FS

// Style is one built-in visual style.
type Style struct {
	Slug      string                     `json:"slug"`
	Name      string                     `json:"name"`
	Summary   string                     `json:"summary"`
	ArtStyle  string                     `json:"artStyle"`
	Style     string                     `json:"style"`
	Poster    string                     `json:"poster"`
	Video     string                     `json:"video"`
	Title     string                     `json:"title"`
	Signature masterdata.VisualSignature `json:"signature"`
}

// Styles returns the embedded styles in their site order.
func Styles() ([]Style, error) {
	b, err := content.ReadFile(dir + "/styles.json")
	if err != nil {
		return nil, err
	}
	var out []Style
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SeedVisual adds the built-in styles once per database. root is the
// Master Data folder. A style the owner already has (same family and art
// style) is skipped, and one the owner deleted is not added back because the
// setting stays "done". On error nothing marks the seed done, so the next
// start tries again.
func SeedVisual(ctx context.Context, st *store.Store, root string) (added int, err error) {
	if v, err := st.GetSetting(ctx, SettingKey); err != nil || v == "done" {
		return 0, err
	}
	styles, err := Styles()
	if err != nil {
		return 0, err
	}
	base := filepath.Join(root, "visual")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return 0, err
	}
	// Insert in reverse so the list (newest first) shows the site order.
	for i := len(styles) - 1; i >= 0; i-- {
		s := styles[i]
		ok, err := seedOne(ctx, st, base, s)
		if err != nil {
			return added, fmt.Errorf("%s: %w", s.Name, err)
		}
		if ok {
			added++
		}
	}
	if err := st.PutSetting(ctx, SettingKey, "done"); err != nil {
		return added, err
	}
	return added, nil
}

// seedOne creates one style and its poster frame. It reports false when the
// style already exists.
func seedOne(ctx context.Context, st *store.Store, base string, s Style) (bool, error) {
	poster, err := content.ReadFile(dir + "/" + s.Poster)
	if err != nil {
		return false, err
	}
	sig, err := json.Marshal(s.Signature)
	if err != nil {
		return false, err
	}
	tmp, err := os.MkdirTemp(base, ".tmp-")
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "01.jpg"), poster, 0o644); err != nil {
		os.RemoveAll(tmp)
		return false, err
	}
	v, err := st.CreateVisualStyle(ctx, store.VisualStyle{
		Name: s.Name, Summary: s.Summary, Family: family, ArtStyle: s.ArtStyle, Signature: sig,
		SigKey: masterdata.VisualKey(family, s.ArtStyle), Style: s.Style, Frames: []string{"01.jpg"},
		Sources: []store.SourceInfo{{Key: "web:" + s.Video, URL: s.Video, Platform: "web", Creator: "Vincentwei1021", Title: s.Title}},
	})
	var dup *store.DuplicateStyleError
	if errors.As(err, &dup) {
		os.RemoveAll(tmp)
		return false, nil
	}
	if err != nil {
		os.RemoveAll(tmp)
		return false, err
	}
	if err := os.Rename(tmp, filepath.Join(base, v.ID)); err != nil {
		os.RemoveAll(tmp)
		if derr := st.DeleteVisualStyle(ctx, v.ID); derr != nil {
			return false, errors.Join(err, derr)
		}
		return false, err
	}
	return true, nil
}
