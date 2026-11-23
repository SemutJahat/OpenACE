// Package mdseed adds the built-in visual styles to Master Data.
package mdseed

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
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

// oldStyleSums holds the SHA-256 of the first-version style text of each
// built-in style (slug -> hex), first version (e50672d/a61a903, as of 24dd2c1).
// A database row whose text still matches is untouched by its owner and is
// upgraded to the current text.
var oldStyleSums = map[string]string{
	"05-cel-boil":     "2fb9a92402fcc34bc1057bdc34b74641d596f4cfe89870baab9337001207713e",
	"03-isometric":    "1ad6c9dd5843fda02a0cdfa701f291f438d49a06d6b50055e4aa75514ff262be",
	"01-flat-vector":  "05a223dd71e0336d117ec7f0523eaae03430870e24825139b2dd73d6756ff9e3",
	"02-line-art":     "b0a071996b0539751e24e47b7de7fb008894e1ddcd3df033ca45042c4712cc54",
	"04-3d-render":    "ed7f93b9d3634822e095d112e7ec1ec6ab269bfd0031eca72ad934e25f64d6dc",
	"08-morph":        "27a9994da4b3b14c19c01480124531e75df520972e3b7750c8f636ef25eedaae",
	"19-paperclip":    "e909e902e12dfd83fd4244efd94ac1bac04504b97b5c3b63d577875aa291d3e2",
	"22-hud":          "81f520f68b027bc92dfc06772cdc5d6508467abf42d725d3a1ffd2cf7a2a22bb",
	"06-collage":      "580d69b3b5192a56efce8b470eff7a296be05f87547f4c51a86e69c976965eaf",
	"12-aurora-glass": "e177db80be256e38d886f438fe46b317c214b96ad2f4b472b46621eae355f2a5",
	"09-bauhaus":      "237776fde104f4c9e84332e64ec92c2080834024cbb66509f0677dd69a2095c6",
	"10-synthwave":    "fd89151f8536772598b46332852350744b3c03aa9c2f145da0ba8bc9a56e6748",
	"20-pixel":        "a9213e9010649b47f011b647389944f439dd0fb515b2dcae9836f36873e4e673",
	"07-liquid":       "65aa0017e12905831f3380bd955d9396622d92f95e3fccf956733781deff1f94",
	"18-hanazi":       "2f1db30463f8b225841a77bdd105ea484b9ac99a15020c36f2fa229ec6980206",
}

// UpgradeVisual replaces the style text of built-in rows that still hold a
// first-version prompt with the current one. Rows the owner edited do not
// match and are left alone. It never creates or deletes rows.
func UpgradeVisual(ctx context.Context, st *store.Store) (updated int, err error) {
	styles, err := Styles()
	if err != nil {
		return 0, err
	}
	bySum := map[string]Style{}
	for _, s := range styles {
		if sum, ok := oldStyleSums[s.Slug]; ok {
			bySum[sum] = s
		}
	}
	rows, err := st.ListVisualStyles(ctx, "", family)
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		h := sha256.Sum256([]byte(r.Style))
		s, ok := bySum[hex.EncodeToString(h[:])]
		if !ok {
			continue
		}
		if _, err := st.UpdateVisualStyle(ctx, r.ID, r.Name, r.Summary, s.Style); err != nil {
			return updated, fmt.Errorf("%s: %w", r.Name, err)
		}
		updated++
	}
	return updated, nil
}
