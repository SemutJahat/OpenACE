package server

import (
	"context"
	"testing"

	"openace/internal/catalog"
	"openace/internal/store"
)

func TestScheduleGlobalBlock(t *testing.T) {
	e := tvEnv(t)
	ctx := context.Background()
	got, err := e.srv.scheduleGlobalBlock(ctx)
	if err != nil || got != errTitleVideoGemKey {
		t.Fatalf("no key: %q %v", got, err)
	}
	e.putGeminiKey(t)
	if got, err := e.srv.scheduleGlobalBlock(ctx); err != nil || got != "" {
		t.Fatalf("key: %q %v", got, err)
	}
	if err := e.srv.cfg.Library.DeleteTeam(ctx, catalog.TitleVideoTeam); err != nil {
		t.Fatal(err)
	}
	want := "team judul-ke-video does not exist; restart OpenACE to restore it"
	if got, err := e.srv.scheduleGlobalBlock(ctx); err != nil || got != want {
		t.Fatalf("team: %q %v", got, err)
	}
}

func TestSchedulePlanBlock(t *testing.T) {
	e := tvEnv(t)
	ctx := context.Background()
	st := e.srv.cfg.Store
	prof := e.profile(t, "claude")
	plan := func(pid string, roles map[string]string) store.ContentPlan {
		return store.ContentPlan{PersonaID: pid, Roles: roles}
	}
	check := func(name string, p store.ContentPlan, want string) {
		t.Helper()
		got, err := e.srv.schedulePlanBlock(ctx, p)
		if err != nil || got != want {
			t.Fatalf("%s: got %q %v, want %q", name, got, err, want)
		}
	}
	pid, _, _ := tvSeed(t, e, store.Persona{Name: "P", Identity: []byte(`{}`)})
	g, err := st.CreatePersona(ctx, store.Persona{Name: "G", Identity: []byte(`{"voice":"gemini:Kore"}`)})
	if err != nil {
		t.Fatal(err)
	}
	gem := g.ID

	check("persona", plan("nope", tvRoles(prof)), errNoPersona)
	check("voice", plan(pid, tvRoles(prof)), errTitleVideoVoice)
	if err := st.PutSetting(ctx, "tts.voice", "gemini:Puck"); err != nil {
		t.Fatal(err)
	}
	el, err := st.CreatePersona(ctx, store.Persona{Name: "E", Identity: []byte(`{"voice":"el123"}`)})
	if err != nil {
		t.Fatal(err)
	}
	check("elevenlabs voice", plan(el.ID, tvRoles(prof)), "ElevenLabs voices are no longer supported; pick a Gemini voice")
	check("gemini ok", plan(gem, tvRoles(prof)), "")
	check("profile", plan(pid, map[string]string{"researcher": "nope"}), "profile for role researcher not found")
	check("ok", plan(pid, tvRoles(prof)), "")
	check("empty roles, no defaults", plan(pid, nil), "role researcher has no profile yet")
	tpl, err := e.srv.cfg.Library.Team(ctx, catalog.TitleVideoTeam)
	if err != nil {
		t.Fatal(err)
	}
	tpl.Roles = tvRoles(prof)
	if err := e.srv.cfg.Library.SaveTeam(ctx, tpl); err != nil {
		t.Fatal(err)
	}
	check("empty roles, team defaults", plan(pid, nil), "")
}

func TestScheduleItemBlock(t *testing.T) {
	e := tvEnv(t)
	ctx := context.Background()
	st := e.srv.cfg.Store
	_, cid, vid := tvSeed(t, e, store.Persona{Name: "P", Identity: []byte(`{}`)})
	it := store.PlanItem{CopywritingID: cid, VisualStyleID: vid}
	check := func(name string, it store.PlanItem, want string) {
		t.Helper()
		got, err := e.srv.scheduleItemBlock(ctx, it)
		if err != nil || got != want {
			t.Fatalf("%s: got %q %v, want %q", name, got, err, want)
		}
	}
	check("ok", it, "")
	if err := st.DeleteVisualStyle(ctx, vid); err != nil {
		t.Fatal(err)
	}
	check("style", it, errNoVisualStyle)
	if err := st.DeleteCopywriting(ctx, cid); err != nil {
		t.Fatal(err)
	}
	check("copy", it, errNoCopywriting)
}
