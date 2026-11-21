package store_test

import (
	"errors"
	"testing"

	"openace/internal/store"
)

func TestYouTubeUploadLifecycle(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "private", BytesTotal: 100})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == "" || a.Status != "queued" || a.CreatedAt.IsZero() || a.UpdatedAt.IsZero() {
		t.Fatalf("created = %+v", a)
	}
	u, err := s.UpdateYouTubeUpload(ctx, a.ID, func(u *store.YouTubeUpload) {
		u.Status = "uploading"
		u.BytesSent = 40
	})
	if err != nil || u.Status != "uploading" || u.BytesSent != 40 || u.UpdatedAt.Before(a.UpdatedAt) {
		t.Fatalf("update = %+v, %v", u, err)
	}
	got, err := s.GetYouTubeUpload(ctx, a.ID)
	if err != nil || got.Status != "uploading" || got.BytesSent != 40 || got.BytesTotal != 100 || got.Privacy != "private" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := s.UpdateYouTubeUpload(ctx, a.ID, func(u *store.YouTubeUpload) { u.Status = "done"; u.VideoID = "abc" }); err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "unlisted"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p2", Privacy: "public"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListYouTubeUploads(ctx, "p1")
	if err != nil || len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID || list[1].VideoID != "abc" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := s.GetYouTubeUpload(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing = %v", err)
	}
	if _, err := s.UpdateYouTubeUpload(ctx, "nope", func(*store.YouTubeUpload) {}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update missing = %v", err)
	}
}

func TestYouTubeUploadOneActive(t *testing.T) {
	s := openTemp(t)
	a, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "private"}); !errors.Is(err, store.ErrUploadActive) {
		t.Fatalf("second = %v, want ErrUploadActive", err)
	}
	if _, err := s.UpdateYouTubeUpload(ctx, a.ID, func(u *store.YouTubeUpload) { u.Status = "done" }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "private"}); err != nil {
		t.Fatalf("after done = %v", err)
	}
}

func TestFailInterruptedUploads(t *testing.T) {
	s := openTemp(t)
	a, _ := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p1", Privacy: "private"})
	b, _ := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p2", Privacy: "private"})
	c, _ := s.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: "p3", Privacy: "private"})
	s.UpdateYouTubeUpload(ctx, b.ID, func(u *store.YouTubeUpload) { u.Status = "uploading" })
	s.UpdateYouTubeUpload(ctx, c.ID, func(u *store.YouTubeUpload) { u.Status = "done"; u.VideoID = "v" })
	n, err := s.FailInterruptedUploads(ctx, "server berhenti saat mengunggah")
	if err != nil || n != 2 {
		t.Fatalf("n = %d, %v", n, err)
	}
	for _, id := range []string{a.ID, b.ID} {
		g, _ := s.GetYouTubeUpload(ctx, id)
		if g.Status != "failed" || g.Error != "server berhenti saat mengunggah" {
			t.Fatalf("%s = %+v", id, g)
		}
	}
	g, _ := s.GetYouTubeUpload(ctx, c.ID)
	if g.Status != "done" || g.Error != "" || g.VideoID != "v" {
		t.Fatalf("done changed: %+v", g)
	}
}
