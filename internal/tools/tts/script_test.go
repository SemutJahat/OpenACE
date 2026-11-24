package tts

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestScriptJSONRoundTrip(t *testing.T) {
	in := Script{Style: "hangat", Lines: []ScriptLine{{"Halo", "ceria"}, {"Dunia", ""}}}
	b, _ := json.Marshal(in)
	got, err := ParseScriptJSON(b)
	if err != nil || !reflect.DeepEqual(got, in) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestParseScriptJSONRejects(t *testing.T) {
	for name, js := range map[string]string{
		"no lines":   `{"style":"x"}`,
		"empty text": `{"style":"x","lines":[{"text":"  "}]}`,
		"no style":   `{"lines":[{"text":"a"}]}`,
		"bad json":   `{`,
	} {
		_, err := ParseScriptJSON([]byte(js))
		var ie InputError
		if !errors.As(err, &ie) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := ParseScriptJSON([]byte(`{"style":"","lines":[{"text":"a"}]}`)); err != nil {
		t.Errorf("empty style allowed: %v", err)
	}
}

func TestScriptFromText(t *testing.T) {
	sc := ScriptFromText("satu\n\n  dua  \n")
	if len(sc.Lines) != 2 || sc.Lines[1].Text != "dua" || sc.Style != "" || sc.Lines[0].Style != "" {
		t.Fatalf("%+v", sc)
	}
}

func TestCheckTags(t *testing.T) {
	ok := Script{Lines: []ScriptLine{{Text: "Ha <laugh> ya <short pause> <long pause> <breath> <chuckle> <sigh> <gasp>"}}}
	if err := CheckTags(ok); err != nil {
		t.Fatal(err)
	}
	bad := Script{Lines: []ScriptLine{{Text: "Wah <excited> keren"}}}
	err := CheckTags(bad)
	var ie InputError
	if !errors.As(err, &ie) || err.Error() != "tag tidak dikenal: <excited>" {
		t.Fatalf("%v", err)
	}
}

func TestSpokenText(t *testing.T) {
	if got := SpokenText("Tahukah kamu <short pause> bahwa"); got != "Tahukah kamu bahwa" {
		t.Fatalf("%q", got)
	}
	if got := SpokenText("a<laugh>b"); got != "a b" {
		t.Fatalf("%q", got)
	}
}

func TestSpokenLenExcludesTags(t *testing.T) {
	sc := Script{Lines: []ScriptLine{{Text: "ab <laugh> cd"}, {Text: "é"}}}
	if n := sc.SpokenLen(); n != 6 {
		t.Fatalf("SpokenLen = %d", n)
	}
	if !reflect.DeepEqual(sc.Spoken(), []string{"ab cd", "é"}) {
		t.Fatalf("%v", sc.Spoken())
	}
}

func TestMatchesText(t *testing.T) {
	sc := Script{Lines: []ScriptLine{{Text: "Satu <breath> dua"}, {Text: "Tiga"}}}
	if n, ok := MatchesText(sc, "Satu dua\nEmpat"); ok || n != 2 {
		t.Fatalf("differs: %d %v", n, ok)
	}
	if n, ok := MatchesText(sc, "  Satu   dua \n\n Tiga\n"); !ok || n != 0 {
		t.Fatalf("whitespace: %d %v", n, ok)
	}
	if n, ok := MatchesText(sc, "Satu dua"); ok || n != 2 {
		t.Fatalf("missing line: %d %v", n, ok)
	}
}
