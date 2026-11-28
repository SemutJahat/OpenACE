package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"openace/internal/store"
)

type recentItem struct {
	ProductionID string         `json:"productionId"`
	Title        string         `json:"title"`
	At           time.Time      `json:"at"`
	YouTube      *ytUploadResp  `json:"youtube"`
	Drive        map[string]any `json:"drive"`
}

func (e *testEnv) recent(t *testing.T, query string) []recentItem {
	t.Helper()
	code, b := e.do(t, "GET", "/api/uploads/recent"+query, nil)
	if code != 200 {
		t.Fatalf("recent: %d %s", code, b)
	}
	var out []recentItem
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRecentUploads(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	yt, _ := exportProduction(t, e, "Lewat YouTube", nil)
	dr, dir := exportProduction(t, e, "Lewat Drive", nil)
	exportProduction(t, e, "Tanpa unggahan", nil)

	if _, err := e.st.CreateYouTubeUpload(ctx, store.YouTubeUpload{ProductionID: yt, Privacy: "private"}); err != nil {
		t.Fatal(err)
	}
	// The Drive archive finishes later than the YouTube upload.
	fin := time.Now().UTC().Add(time.Hour)
	if err := writeDriveState(dir, driveState{State: "done", FolderURL: "https://drive/x", FinishedAt: fin}); err != nil {
		t.Fatal(err)
	}

	got := e.recent(t, "")
	if len(got) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(got), got)
	}
	if got[0].ProductionID != dr || got[1].ProductionID != yt {
		t.Errorf("order = %s, %s; want the Drive production first", got[0].Title, got[1].Title)
	}
	if got[0].Title != "Lewat Drive" || got[0].Drive == nil || got[0].YouTube != nil {
		t.Errorf("drive item = %+v", got[0])
	}
	if got[1].YouTube == nil || got[1].Drive != nil {
		t.Errorf("youtube item = %+v (no Drive state: drive must be null)", got[1])
	}
	if !got[0].At.After(got[1].At) {
		t.Errorf("at not descending: %v, %v", got[0].At, got[1].At)
	}
	if one := e.recent(t, "?limit=1"); len(one) != 1 || one[0].ProductionID != dr {
		t.Errorf("limit=1 = %+v", one)
	}
}
