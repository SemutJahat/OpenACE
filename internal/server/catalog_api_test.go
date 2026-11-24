package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openace/internal/store"
	"openace/internal/tools/image"
)

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

func wantCode(t *testing.T, what string, code int, body []byte, want int) {
	t.Helper()
	if code != want {
		t.Fatalf("%s: %d %s, want %d", what, code, body, want)
	}
}

const skillMD = "---\nname: %s\ndescription: Skill uji.\n---\n\n# Uji\n\nIsi skill.\n"

func TestRolesTeamsSkillsRoutes(t *testing.T) {
	e := newEnv(t)

	// Roles.
	code, body := e.do(t, "GET", "/api/roles", nil)
	wantCode(t, "list roles", code, body, 200)
	roles := decode[[]map[string]any](t, body)
	if len(roles) != 14 {
		t.Fatalf("roles %s", body)
	}
	byID := map[string]map[string]any{}
	for _, r := range roles {
		byID[r["id"].(string)] = r
		for _, k := range []string{"name", "goal", "instructions", "outputs", "skills", "defaultProfileId", "inUse"} {
			if _, ok := r[k]; !ok || r[k] == nil {
				t.Fatalf("role %v lacks %s", r, k)
			}
		}
	}
	if byID["researcher"]["inUse"] != true || byID["director"]["inUse"] != false {
		t.Fatalf("inUse: %v %v", byID["researcher"], byID["director"])
	}
	if sk, _ := byID["researcher"]["skills"].([]any); len(sk) != 1 || sk[0] != "research-sources" {
		t.Fatalf("researcher skills %v", byID["researcher"]["skills"])
	}

	role := map[string]any{"name": "Penyunting", "goal": "Menyunting", "instructions": "Sunting naskah.",
		"outputs": []string{"script/edit.md"}, "skills": []string{"platform-specs"}, "inUse": true}
	code, body = e.do(t, "PUT", "/api/roles/penyunting", role)
	wantCode(t, "put role", code, body, 200)
	if got := decode[map[string]any](t, body); got["id"] != "penyunting" || got["inUse"] != false || got["instructions"] != "Sunting naskah." {
		t.Fatalf("saved role %s", body)
	}
	for name, edit := range map[string]func(m map[string]any){
		"blank name":    func(m map[string]any) { m["name"] = " " },
		"unknown skill": func(m map[string]any) { m["skills"] = []string{"tidak-ada"} },
	} {
		m := map[string]any{}
		for k, v := range role {
			m[k] = v
		}
		edit(m)
		code, body = e.do(t, "PUT", "/api/roles/penyunting", m)
		wantCode(t, name, code, body, 400)
	}
	code, body = e.do(t, "PUT", "/api/roles/Bad_ID", role)
	wantCode(t, "bad role id", code, body, 400)
	code, body = e.do(t, "DELETE", "/api/roles/researcher", nil)
	wantCode(t, "delete role in use", code, body, 409)

	// Teams.
	code, body = e.do(t, "GET", "/api/teams", nil)
	wantCode(t, "list teams", code, body, 200)
	teams := decode[[]map[string]any](t, body)
	// Five built-in teams plus the test team newEnv adds.
	var jv map[string]any
	for _, tm := range teams {
		if tm["id"] == "judul-ke-video" {
			jv = tm
		}
	}
	if len(teams) != 6 || jv == nil || jv["builtin"] != true || jv["contentType"] != "video" {
		t.Fatalf("teams %s", body)
	}
	for _, w := range []string{`"after":[]`, `"roles":{}`, `"imageEngines":{}`} {
		if !strings.Contains(string(body), w) {
			t.Fatalf("teams lack %s: %s", w, body)
		}
	}
	if err := e.st.SeedImageEngines(context.Background(), image.Builtins()); err != nil {
		t.Fatal(err)
	}
	team := map[string]any{"name": "Tim Saya", "contentType": "video", "builtin": true,
		"stages":       []map[string]any{{"id": "a", "role": "researcher"}, {"id": "b", "role": "penyunting", "after": []string{"a"}}},
		"roles":        map[string]string{"researcher": ""},
		"imageEngines": map[string]string{"penyunting": "gemini"}}
	code, body = e.do(t, "PUT", "/api/teams/tim-saya", team)
	wantCode(t, "put team", code, body, 200)
	if got := decode[map[string]any](t, body); got["builtin"] != false || got["id"] != "tim-saya" {
		t.Fatalf("saved team %s", body)
	}
	code, body = e.do(t, "DELETE", "/api/roles/penyunting", nil)
	wantCode(t, "delete role used by a new team", code, body, 409)
	for name, stages := range map[string]any{
		"no stages":    []map[string]any{},
		"unknown role": []map[string]any{{"id": "a", "role": "hantu"}},
		"cycle":        []map[string]any{{"id": "a", "role": "researcher", "after": []string{"b"}}, {"id": "b", "role": "researcher", "after": []string{"a"}}},
	} {
		m := map[string]any{"name": "X", "contentType": "video", "stages": stages}
		code, body = e.do(t, "PUT", "/api/teams/tim-salah", m)
		wantCode(t, name, code, body, 400)
	}
	code, body = e.do(t, "PUT", "/api/teams/tim-salah", map[string]any{"name": "X", "contentType": "video",
		"stages": []map[string]any{{"id": "a", "role": "researcher"}}, "imageEngines": map[string]string{"researcher": "hantu"}})
	wantCode(t, "unknown image engine", code, body, 400)
	if !strings.Contains(string(body), "mesin gambar untuk peran researcher tidak dikenal: hantu") {
		t.Fatalf("unknown image engine: %s", body)
	}
	// builtin comes from the store, never from the client.
	code, body = e.do(t, "PUT", "/api/teams/carousel", map[string]any{"name": "Riset", "contentType": "carousel", "builtin": false,
		"stages": []map[string]any{{"id": "research", "role": "researcher"}}})
	wantCode(t, "edit builtin team", code, body, 200)
	if got := decode[map[string]any](t, body); got["builtin"] != true || got["name"] != "Riset" {
		t.Fatalf("edited builtin team %s", body)
	}
	code, body = e.do(t, "DELETE", "/api/teams/carousel", nil)
	wantCode(t, "delete builtin team", code, body, 409)
	// Stage outputs survive a save and are validated.
	code, body = e.do(t, "PUT", "/api/teams/tim-slide", map[string]any{"name": "Slide", "contentType": "carousel",
		"stages": []map[string]any{{"id": "compose", "role": "composer", "outputs": []string{"slides/*.png"}}, {"id": "b", "role": "researcher", "after": []string{"compose"}}}})
	wantCode(t, "team with stage outputs", code, body, 200)
	if got := decode[teamJSON](t, body); len(got.Stages) != 2 || len(got.Stages[0].Outputs) != 1 || got.Stages[0].Outputs[0] != "slides/*.png" || got.Stages[1].Outputs != nil {
		t.Fatalf("stage outputs %s", body)
	}
	code, body = e.do(t, "PUT", "/api/teams/tim-slide", map[string]any{"name": "Slide", "contentType": "carousel",
		"stages": []map[string]any{{"id": "compose", "role": "composer", "outputs": []string{"../luar.png"}}}})
	wantCode(t, "bad stage outputs", code, body, 400)
	code, body = e.do(t, "DELETE", "/api/teams/tim-saya", nil)
	wantCode(t, "delete team", code, body, 204)
	code, body = e.do(t, "DELETE", "/api/teams/tim-saya", nil)
	wantCode(t, "delete team again", code, body, 404)
	code, body = e.do(t, "DELETE", "/api/roles/penyunting", nil)
	wantCode(t, "delete role", code, body, 204)
	code, body = e.do(t, "DELETE", "/api/roles/penyunting", nil)
	wantCode(t, "delete role again", code, body, 404)

	// Skills.
	code, body = e.do(t, "GET", "/api/skills", nil)
	wantCode(t, "list skills", code, body, 200)
	list := decode[[]map[string]any](t, body)
	if len(list) != 19 || strings.Contains(string(body), `"dir"`) || strings.Contains(string(body), os.Getenv("OPENACE_HOME")) {
		t.Fatalf("skills %s", body)
	}
	for _, sk := range list {
		if sk["builtin"] != true || sk["edited"] != false || sk["description"] == "" {
			t.Fatalf("skill %v", sk)
		}
	}
	code, body = e.do(t, "GET", "/api/skills/research-sources", nil)
	wantCode(t, "get skill", code, body, 200)
	got := decode[map[string]any](t, body)
	content, _ := got["content"].(string)
	if got["name"] != "research-sources" || !strings.Contains(content, "name: research-sources") || got["description"] == "" {
		t.Fatalf("skill %s", body)
	}
	if strings.Contains(string(body), `"dir"`) {
		t.Fatalf("skill shows its folder: %s", body)
	}
	code, body = e.do(t, "PUT", "/api/skills/research-sources", map[string]string{"content": content + "\nTambahan pemilik.\n"})
	wantCode(t, "put skill", code, body, 200)
	if got := decode[map[string]any](t, body); got["edited"] != true {
		t.Fatalf("edited skill %s", body)
	}
	code, body = e.do(t, "PUT", "/api/skills/research-sources", map[string]string{"content": "tanpa frontmatter"})
	wantCode(t, "put invalid skill", code, body, 400)
	big := strings.Repeat("x", 256<<10+1)
	code, body = e.do(t, "PUT", "/api/skills/research-sources", map[string]string{"content": big})
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("put big skill: %d, want 413", code)
	}
	code, body = e.do(t, "PUT", "/api/skills/skill-saya", map[string]string{"content": strings.Replace(skillMD, "%s", "skill-saya", 1)})
	wantCode(t, "put new skill", code, body, 200)
	if got := decode[map[string]any](t, body); got["builtin"] != false || got["name"] != "skill-saya" {
		t.Fatalf("new skill %s", body)
	}
	code, body = e.do(t, "POST", "/api/skills/research-sources/reset", nil)
	wantCode(t, "reset skill", code, body, 200)
	if got := decode[map[string]any](t, body); got["edited"] != false {
		t.Fatalf("reset skill %s", body)
	}
	code, body = e.do(t, "POST", "/api/skills/skill-saya/reset", nil)
	wantCode(t, "reset own skill", code, body, 404)
	code, body = e.do(t, "DELETE", "/api/skills/research-sources", nil)
	wantCode(t, "delete builtin skill", code, body, 409)
	code, body = e.do(t, "DELETE", "/api/skills/skill-saya", nil)
	wantCode(t, "delete skill", code, body, 204)
	code, body = e.do(t, "GET", "/api/skills/skill-saya", nil)
	wantCode(t, "get deleted skill", code, body, 404)
	code, body = e.do(t, "DELETE", "/api/skills/skill-saya", nil)
	wantCode(t, "delete skill again", code, body, 404)
	code, body = e.do(t, "GET", "/api/skills/Bad_Name", nil)
	wantCode(t, "bad skill name", code, body, 400)

	// The old route is gone.
	code, body = e.do(t, "GET", "/api/templates", nil)
	wantCode(t, "templates", code, body, 404)
}

func TestCatalogRoutesWithoutLibraries(t *testing.T) {
	e := newEnvWith(t, func(c *Config) { c.Library, c.Skills = nil, nil })
	for _, path := range []string{"/api/roles", "/api/teams", "/api/skills"} {
		code, body := e.do(t, "GET", path, nil)
		wantCode(t, path, code, body, http.StatusServiceUnavailable)
	}
}

func TestImportSkillRoute(t *testing.T) {
	e := newEnv(t)
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte(strings.Replace(skillMD, "%s", "impor-uji", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "contoh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "contoh", "a.md"), []byte("contoh"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "POST", "/api/skills/import", map[string]string{"dir": src})
	wantCode(t, "import", code, body, http.StatusCreated)
	if got := decode[map[string]any](t, body); got["name"] != "impor-uji" || got["builtin"] != false || strings.Contains(string(body), `"dir"`) {
		t.Fatalf("imported %s", body)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("OPENACE_HOME"), "skills", "impor-uji", "contoh", "a.md")); err != nil {
		t.Fatalf("imported files: %v", err)
	}
	code, body = e.do(t, "GET", "/api/skills", nil)
	if code != 200 || !strings.Contains(string(body), `"impor-uji"`) {
		t.Fatalf("list after import: %d %s", code, body)
	}
	code, body = e.do(t, "POST", "/api/skills/import", map[string]string{"dir": src})
	wantCode(t, "import twice", code, body, http.StatusConflict)
	code, body = e.do(t, "POST", "/api/skills/import", map[string]string{"dir": "relatif/folder"})
	wantCode(t, "relative dir", code, body, http.StatusBadRequest)
	code, body = e.do(t, "POST", "/api/skills/import", map[string]string{"dir": t.TempDir()})
	wantCode(t, "dir without SKILL.md", code, body, http.StatusBadRequest)
	code, body = e.do(t, "POST", "/api/skills/import", map[string]string{"dir": ""})
	wantCode(t, "empty dir", code, body, http.StatusBadRequest)
}

func TestCreateProductionUsesTeamDefaults(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	pa, pb := e.profile(t, "claude"), e.profile(t, "codex")
	code, body := e.do(t, "PUT", "/api/teams/tim-def", map[string]any{"name": "Default", "contentType": "video",
		"stages": []map[string]any{{"id": "research", "role": "researcher"}, {"id": "script", "role": "scriptwriter", "after": []string{"research"}}},
		"roles":  map[string]string{"researcher": pa, "scriptwriter": ""}})
	wantCode(t, "put team", code, body, 200)

	create := func(m map[string]any) (int, []byte) {
		req := map[string]any{"title": "Lebah", "brief": "b", "teamId": "tim-def", "platforms": []string{"tiktok"}}
		for k, v := range m {
			req[k] = v
		}
		return e.do(t, "POST", "/api/productions", req)
	}
	// The team's empty scriptwriter must come from the request.
	code, body = create(nil)
	wantCode(t, "missing profile", code, body, 400)
	if !strings.Contains(string(body), "peran scriptwriter belum punya profil") {
		t.Fatalf("missing profile message: %s", body)
	}
	code, body = create(map[string]any{"teamId": "tidak-ada", "roles": map[string]string{"researcher": pa, "scriptwriter": pa}})
	wantCode(t, "unknown team", code, body, 400)

	code, body = create(map[string]any{"roles": map[string]string{"scriptwriter": pb}, "imageEngine": "codex-cli"})
	wantCode(t, "unknown image engine", code, body, 400)
	if !strings.Contains(string(body), "mesin gambar tidak dikenal: codex-cli") {
		t.Fatalf("unknown image engine: %s", body)
	}
	if err := e.st.SeedImageEngines(context.Background(), image.Builtins()); err != nil {
		t.Fatal(err)
	}
	code, body = create(map[string]any{"roles": map[string]string{"scriptwriter": pb}, "imageEngine": "codex-cli"})
	wantCode(t, "create", code, body, 201)
	r := decode[prodResp](t, body)
	roles, _ := r.Production["roles"].(map[string]any)
	if roles["researcher"] != pa || roles["scriptwriter"] != pb || r.Production["templateId"] != "tim-def" ||
		r.Production["imageEngine"] != "codex-cli" {
		t.Fatalf("production %v", r.Production)
	}
	if len(r.Tasks) != 2 || r.Tasks[0]["profileId"] != pa || r.Tasks[1]["profileId"] != pb {
		t.Fatalf("tasks %v", r.Tasks)
	}

	// The request wins over the team's default.
	code, body = create(map[string]any{"roles": map[string]string{"researcher": pb, "scriptwriter": pb}})
	wantCode(t, "override", code, body, 201)
	r = decode[prodResp](t, body)
	if roles, _ := r.Production["roles"].(map[string]any); roles["researcher"] != pb {
		t.Fatalf("override %v", r.Production)
	}

	// Asset IDs go to the asset library before tasks start.
	oldLock := lockAssets
	t.Cleanup(func() { lockAssets = oldLock })
	var gotIDs []string
	var tasksThen int
	lockAssets = func(s *Server, ctx context.Context, p store.Production, ids []string) error {
		gotIDs = ids
		ts, _ := s.cfg.Store.ListTasks(ctx, p.ID)
		tasksThen = len(ts)
		if _, err := os.Stat(filepath.Join(p.Dir, "assets")); err != nil {
			t.Errorf("assets folder: %v", err)
		}
		return nil
	}
	for _, id := range []string{"a1", "a2"} {
		if _, err := e.st.CreateAsset(context.Background(), store.Asset{ID: id, Kind: "character", Name: id, Status: "active", Origin: "upload"}, []string{"a.png"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	code, body = create(map[string]any{"roles": map[string]string{"scriptwriter": pb}, "assetIds": []string{"a1", "a2"}})
	wantCode(t, "create with assets", code, body, 201)
	if strings.Join(gotIDs, ",") != "a1,a2" || tasksThen != 0 {
		t.Fatalf("lockAssets got %v with %d tasks", gotIDs, tasksThen)
	}
	lockAssets = func(*Server, context.Context, store.Production, []string) error {
		return badInput{"aset tidak ditemukan: zz"}
	}
	code, body = create(map[string]any{"roles": map[string]string{"scriptwriter": pb}, "assetIds": []string{"a1"}})
	wantCode(t, "create when locking fails", code, body, 400)
}

func TestSkillShowOnlyOwnRole(t *testing.T) {
	e := newProdEnv(t, map[string]string{"": sleepScript}, nil)
	tid, sid, token, _ := e.runningTask(t)
	call := func(action, name string) (int, string) {
		return e.agentCall(t, action, map[string]any{"session": sid, "token": token, "task": tid, "name": name})
	}
	code, out := call("skill-show", "research-sources")
	if code != 200 || !strings.Contains(out, "name: research-sources") {
		t.Fatalf("skill show: %d %s", code, out)
	}
	code, out = call("skill-path", "research-sources")
	var p struct{ Path string }
	if code != 200 || json.Unmarshal([]byte(out), &p) != nil || !filepath.IsAbs(p.Path) {
		t.Fatalf("skill path: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(p.Path, "SKILL.md")); err != nil || filepath.Base(p.Path) != "research-sources" {
		t.Fatalf("skill path %s: %v", p.Path, err)
	}
	for _, action := range []string{"skill-show", "skill-path"} {
		code, out = call(action, "narration-tts")
		if code != http.StatusForbidden || !strings.Contains(out, "peran ini tidak boleh memakai skill narration-tts") {
			t.Fatalf("%s of another role's skill: %d %s, want 403", action, code, out)
		}
		code, out = call(action, "")
		if code != http.StatusForbidden {
			t.Fatalf("%s without a name: %d %s, want 403", action, code, out)
		}
		code, out = e.agentCall(t, action, map[string]any{"session": sid, "token": "salah", "task": tid, "name": "research-sources"})
		if code != http.StatusForbidden || strings.Contains(out, "name:") {
			t.Fatalf("%s with a bad token: %d %s, want 403", action, code, out)
		}
	}

	// A skill the role names but the library lost is the agent's to fix: 400.
	code, body := e.do(t, "PUT", "/api/skills/hilang", map[string]string{"content": strings.Replace(skillMD, "%s", "hilang", 1)})
	wantCode(t, "put skill", code, body, 200)
	code, body = e.do(t, "GET", "/api/roles", nil)
	wantCode(t, "roles", code, body, 200)
	var researcher map[string]any
	for _, r := range decode[[]map[string]any](t, body) {
		if r["id"] == "researcher" {
			researcher = r
		}
	}
	researcher["skills"] = []string{"research-sources", "hilang"}
	code, body = e.do(t, "PUT", "/api/roles/researcher", researcher)
	wantCode(t, "put role", code, body, 200)
	code, out = call("skill-show", "hilang")
	if code != 200 {
		t.Fatalf("skill show of new skill: %d %s", code, out)
	}
	code, body = e.do(t, "DELETE", "/api/skills/hilang", nil)
	wantCode(t, "delete skill", code, body, 204)
	code, out = call("skill-show", "hilang")
	if code != http.StatusBadRequest {
		t.Fatalf("skill show of deleted skill: %d %s, want 400", code, out)
	}
}

// TestRolesUsesImages: usesImages is true for roles whose instructions or
// skills run `openace image`, false for the others, and follows an edited
// skill.
func TestRolesUsesImages(t *testing.T) {
	e := newEnv(t)
	uses := func() map[string]bool {
		code, body := e.do(t, "GET", "/api/roles", nil)
		wantCode(t, "list roles", code, body, 200)
		out := map[string]bool{}
		for _, r := range decode[[]map[string]any](t, body) {
			v, ok := r["usesImages"].(bool)
			if !ok {
				t.Fatalf("role %v lacks usesImages", r["id"])
			}
			out[r["id"].(string)] = v
		}
		return out
	}
	got := uses()
	for _, id := range []string{"animator", "designer"} {
		if !got[id] {
			t.Errorf("%s: usesImages false, want true", id)
		}
	}
	for _, id := range []string{"researcher", "narration-writer", "narrator", "storyboarder", "reviewer", "publisher"} {
		if got[id] {
			t.Errorf("%s: usesImages true, want false", id)
		}
	}
	// A role whose skill gains an image step now uses images.
	role := map[string]any{"name": "Penyunting", "goal": "Menyunting", "instructions": "Sunting naskah.",
		"outputs": []string{"script/edit.md"}, "skills": []string{"gambar-uji"}}
	if err := e.srv.cfg.Skills.Put("gambar-uji", "---\nname: gambar-uji\ndescription: Skill uji.\n---\n\nBuat latar dengan `\"$OPENACE_BIN\" image`.\n"); err != nil {
		t.Fatal(err)
	}
	code, body := e.do(t, "PUT", "/api/roles/penyunting", role)
	wantCode(t, "put role", code, body, 200)
	if got := decode[map[string]any](t, body); got["usesImages"] != true {
		t.Fatalf("saved role %s", body)
	}
	if !uses()["penyunting"] {
		t.Fatal("penyunting: usesImages false after its skill runs openace image")
	}
}
