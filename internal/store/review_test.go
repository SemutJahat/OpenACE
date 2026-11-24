package store_test

import (
	"fmt"
	"testing"
	"time"

	"openace/internal/store"
)

func TestTaskReviewFieldsRoundTrip(t *testing.T) {
	s := openTemp(t)
	out, err := s.CreateTasks(ctx, []store.Task{{ProductionID: "p", Status: "queued", RetryNote: "perbaiki hook", ReviewRounds: 2, AwaitingApproval: true}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, out[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RetryNote != "perbaiki hook" || got.ReviewRounds != 2 || !got.AwaitingApproval {
		t.Fatalf("%+v", got)
	}
	got.RetryNote, got.ReviewRounds, got.AwaitingApproval = "", 3, false
	if err := s.UpdateTask(ctx, got); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetTask(ctx, out[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RetryNote != "" || got.ReviewRounds != 3 || got.AwaitingApproval {
		t.Fatalf("%+v", got)
	}
}

func TestTaskPendingReviewRoundTrip(t *testing.T) {
	s := openTemp(t)
	out, err := s.CreateTasks(ctx, []store.Task{{ProductionID: "p", Status: "needs_you", PendingReview: "reviews/round-1.json"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, out[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingReview != "reviews/round-1.json" {
		t.Fatalf("after create %+v", got)
	}
	got.PendingReview = "reviews/round-2.json"
	if err := s.UpdateTask(ctx, got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetTask(ctx, out[0].ID); err != nil || got.PendingReview != "reviews/round-2.json" {
		t.Fatalf("after update %+v %v", got, err)
	}
	got.PendingReview = ""
	if err := s.UpdateTask(ctx, got); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListTasks(ctx, "p")
	if err != nil || len(l) != 1 || l[0].PendingReview != "" {
		t.Fatalf("after clear %+v %v", l, err)
	}
}

func TestDirectorUpsertAndEnd(t *testing.T) {
	s := openTemp(t)
	if _, err := s.GetDirector(ctx, "p1"); err != store.ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	if err := s.PutDirector(ctx, store.Director{ProductionID: "p1", ProfileID: "pr", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutDirector(ctx, store.Director{ProductionID: "p1", SessionID: "s1", ProfileID: "pr2", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	d, err := s.GetDirector(ctx, "p1")
	if err != nil || d.SessionID != "s1" || d.ProfileID != "pr2" || d.Ended || !d.StartedAt.Equal(at) {
		t.Fatalf("%+v %v", d, err)
	}
	if err := s.SetDirectorEnded(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	d, err = s.GetDirector(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Ended {
		t.Fatal("not ended")
	}
	if err := s.SetDirectorEnded(ctx, "nope"); err != store.ErrNotFound {
		t.Fatalf("got %v", err)
	}
	l, err := s.ListDirectors(ctx)
	if err != nil || len(l) != 1 {
		t.Fatalf("%v %v", l, err)
	}
}

func TestChatMessagesLastN(t *testing.T) {
	s := openTemp(t)
	base := time.Now().UTC()
	for i := 0; i < 250; i++ {
		m, err := s.AddChatMessage(ctx, store.ChatMessage{ProductionID: "p", Author: "owner", Text: fmt.Sprint(i), At: base.Add(time.Duration(i) * time.Millisecond)})
		if err != nil || m.ID == "" {
			t.Fatal(m, err)
		}
	}
	if _, err := s.AddChatMessage(ctx, store.ChatMessage{ProductionID: "other", Author: "system", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	l, err := s.ListChatMessages(ctx, "p", 200)
	if err != nil || len(l) != 200 {
		t.Fatalf("%d %v", len(l), err)
	}
	if l[0].Text != "50" || l[199].Text != "249" {
		t.Fatalf("%s %s", l[0].Text, l[199].Text)
	}
	m, err := s.AddChatMessage(ctx, store.ChatMessage{ProductionID: "z", Author: "director", Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if m.At.IsZero() {
		t.Fatal("At not filled")
	}
}

func TestChatRejectsUnknownAuthor(t *testing.T) {
	s := openTemp(t)
	if _, err := s.AddChatMessage(ctx, store.ChatMessage{ProductionID: "p", Author: "bot", Text: "x"}); err == nil {
		t.Fatal("want error")
	}
}

func TestActivateDraftsOfOnlyThatProduction(t *testing.T) {
	s := openTemp(t)
	mk := func(prod, status string) string {
		a, err := s.CreateAsset(ctx, store.Asset{Kind: "skill", Name: "n", Status: status, SourceProductionID: prod}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	a1, a2 := mk("p1", "draft"), mk("p1", "draft")
	b := mk("p2", "draft")
	c := mk("p1", "archived")
	ids, err := s.ActivateDraftsOf(ctx, "p1")
	if err != nil || len(ids) != 2 {
		t.Fatalf("%v %v", ids, err)
	}
	for _, id := range []string{a1, a2} {
		a, err := s.GetAsset(ctx, id)
		if err != nil || a.Status != "active" {
			t.Fatalf("%s %s %v", id, a.Status, err)
		}
	}
	if a, err := s.GetAsset(ctx, b); err != nil || a.Status != "draft" {
		t.Fatal(a.Status)
	}
	if a, err := s.GetAsset(ctx, c); err != nil || a.Status != "archived" {
		t.Fatal(a.Status)
	}
}

func TestChatNonPositiveLimitDefaultsTo200(t *testing.T) {
	s := openTemp(t)
	for i := 0; i < 210; i++ {
		if _, err := s.AddChatMessage(ctx, store.ChatMessage{ProductionID: "p", Author: "owner", Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.ListChatMessages(ctx, "p", 0)
	if err != nil || len(l) != 200 {
		t.Fatalf("%d %v", len(l), err)
	}
}

func TestPutDirectorZeroStartedAtDefaultsToNow(t *testing.T) {
	s := openTemp(t)
	if err := s.PutDirector(ctx, store.Director{ProductionID: "p", ProfileID: "pr"}); err != nil {
		t.Fatal(err)
	}
	d, err := s.GetDirector(ctx, "p")
	if err != nil || d.StartedAt.IsZero() || time.Since(d.StartedAt) > time.Minute {
		t.Fatalf("%+v %v", d, err)
	}
}
