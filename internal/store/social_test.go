package store_test

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"openace/internal/store"
)

func TestSocialAccountCRUD(t *testing.T) {
	s := openTemp(t)
	if _, err := s.CreateSocialAccount(ctx, store.SocialAccount{Platform: "myspace", Name: "x"}); err == nil {
		t.Fatal("unknown platform accepted")
	}
	tt, err := s.CreateSocialAccount(ctx, store.SocialAccount{Platform: "tiktok", Name: "Zed"})
	if err != nil || tt.ID == "" || tt.CreatedAt.IsZero() {
		t.Fatalf("%+v %v", tt, err)
	}
	b, _ := s.CreateSocialAccount(ctx, store.SocialAccount{Platform: "youtube", Name: "Bravo", ExternalID: "UC1"})
	a, _ := s.CreateSocialAccount(ctx, store.SocialAccount{Platform: "youtube", Name: "alfa"})
	ig, _ := s.CreateSocialAccount(ctx, store.SocialAccount{Platform: "instagram", Name: "Ig"})
	l, err := s.ListSocialAccounts(ctx)
	if err != nil || len(l) != 4 || l[0].ID != a.ID || l[1].ID != b.ID || l[2].ID != ig.ID || l[3].ID != tt.ID {
		t.Fatalf("list %+v %v", l, err)
	}
	f, err := s.FindSocialAccountByExternal(ctx, "youtube", "UC1")
	if err != nil || f.ID != b.ID {
		t.Fatalf("find %+v %v", f, err)
	}
	if _, err := s.FindSocialAccountByExternal(ctx, "youtube", "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	b.Name, b.Handle, b.URL, b.PersonaID = "Bravo2", "@b", "https://x", "p1"
	b.ExternalID = "ignored"
	u, err := s.UpdateSocialAccount(ctx, b)
	if err != nil || u.Name != "Bravo2" || u.Handle != "@b" || u.URL != "https://x" || u.PersonaID != "p1" || u.ExternalID != "UC1" {
		t.Fatalf("update %+v %v", u, err)
	}
	if _, err := s.UpdateSocialAccount(ctx, store.SocialAccount{ID: "nope"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.GetSocialAccount(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.DeleteSocialAccount(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSocialAccount(ctx, b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDeletePersonaClearsSocialAccounts(t *testing.T) {
	s := openTemp(t)
	p, err := s.CreatePersona(ctx, store.Persona{Name: "Brand"})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.CreateSocialAccount(ctx, store.SocialAccount{Platform: "facebook", Name: "Fb", PersonaID: p.ID})
	if err := s.DeletePersona(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	g, err := s.GetSocialAccount(ctx, a.ID)
	if err != nil || g.PersonaID != "" {
		t.Fatalf("%+v %v", g, err)
	}
	if err := s.DeletePersona(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestYouTubeUploadAccountID(t *testing.T) {
	s := openTemp(t)
	u, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "prod", Privacy: "private", AccountID: "acc1"})
	if err != nil || u.AccountID != "acc1" {
		t.Fatalf("%+v %v", u, err)
	}
	g, err := s.GetYouTubeUpload(ctx, u.ID)
	if err != nil || g.AccountID != "acc1" {
		t.Fatalf("%+v %v", g, err)
	}
	g, err = s.UpdateYouTubeUpload(ctx, u.ID, func(x *store.YouTubeUpload) { x.AccountID = "acc2" })
	if err != nil || g.AccountID != "acc2" {
		t.Fatalf("%+v %v", g, err)
	}
}

// Migration 21 adds social_accounts and youtube_uploads.account_id: an upload
// from before it reads with an empty account.
func TestUpgradeAddsSocialAccounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	n := len(store.Migrations) - 1
	for i, m := range store.Migrations[:n] {
		if _, err := db.Exec(m); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	const at = "2026-10-01T10:00:00.000000000Z"
	for _, q := range []string{
		fmt.Sprintf(`PRAGMA user_version=%d`, n),
		`INSERT INTO youtube_uploads (id, production_id, privacy, status, video_id, error, bytes_sent, bytes_total, created_at, updated_at)
		 VALUES ('u1','prod','private','done','v','',0,0,'` + at + `','` + at + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, err := st.GetYouTubeUpload(ctx, "u1")
	if err != nil || u.AccountID != "" {
		t.Fatalf("%+v %v", u, err)
	}
	if l, err := st.ListSocialAccounts(ctx); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}
