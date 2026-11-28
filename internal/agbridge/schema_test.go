package agbridge

import (
	"encoding/json"
	"reflect"
	"testing"
)

func schemaOf(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad schema %s: %v", s, err)
	}
	return m
}

func TestCleanSchema(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"type array with null", `{"type":["string","null"]}`, `{"type":"string","nullable":true}`},
		{"anyOf takes object branch",
			`{"anyOf":[{"type":"string"},{"type":"object","properties":{"a":{"type":"string"}}}]}`,
			`{"type":"object","properties":{"a":{"type":"string"}}}`},
		{"oneOf without object takes first branch, null makes nullable",
			`{"oneOf":[{"type":"null"},{"type":"integer"}]}`,
			`{"type":"integer","nullable":true}`},
		{"dropped keys",
			`{"$schema":"x","type":"object","additionalProperties":false,"properties":{"s":{"type":"string","default":"d","pattern":"^a","minLength":1,"description":"keep"}}}`,
			`{"type":"object","properties":{"s":{"type":"string","description":"keep"}}}`},
		{"const becomes enum", `{"type":"string","const":"x"}`, `{"type":"string","enum":["x"]}`},
		// Cloud Code: "Invalid value at ...enum[0] (TYPE_STRING), true" (live,
		// Codex's create_worktree tool, 2026-11-28).
		{"boolean enum dropped", `{"type":"boolean","enum":[true]}`, `{"type":"boolean"}`},
		{"boolean const dropped", `{"type":"boolean","const":false}`, `{"type":"boolean"}`},
		{"integer enum dropped", `{"type":"integer","enum":[1,2]}`, `{"type":"integer"}`},
		{"string enum keeps strings only", `{"type":"string","enum":["a",null,1,"b"]}`, `{"type":"string","enum":["a","b"]}`},
		{"string enum with no strings dropped", `{"type":"string","enum":[1]}`, `{"type":"string"}`},
		{"required filtered",
			`{"type":"object","properties":{"a":{"type":"string"}},"required":["a","b"]}`,
			`{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`},
		{"required all unknown is removed",
			`{"type":"object","properties":{},"required":["b"]}`,
			`{"type":"object","properties":{}}`},
		{"array without items", `{"type":"array"}`, `{"type":"array","items":{}}`},
		{"nested array items cleaned",
			`{"type":"array","items":{"type":["number","null"],"minimum":0}}`,
			`{"type":"array","items":{"type":"number","nullable":true}}`},
		{"parametersJsonSchema wrapper",
			`{"parametersJsonSchema":{"type":"object","properties":{"q":{"type":"string"}}}}`,
			`{"type":"object","properties":{"q":{"type":"string"}}}`},
		{"parameters wrapper",
			`{"parameters":{"type":"object","properties":{"q":{"type":"string"}}}}`,
			`{"type":"object","properties":{"q":{"type":"string"}}}`},
		{"property named like a keyword survives",
			`{"type":"object","properties":{"type":{"type":"string"},"default":{"type":"boolean"}}}`,
			`{"type":"object","properties":{"type":{"type":"string"},"default":{"type":"boolean"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := cleanSchema(schemaOf(t, tc.in))
			want := schemaOf(t, tc.want)
			if !reflect.DeepEqual(normJSON(t, got), normJSON(t, want)) {
				gb, _ := json.Marshal(got)
				t.Errorf("cleanSchema(%s)\n got %s\nwant %s", tc.in, gb, tc.want)
			}
		})
	}
}

func TestCleanSchemaDoesNotMutateInput(t *testing.T) {
	in := schemaOf(t, `{"type":"object","additionalProperties":false,"properties":{"a":{"type":["string","null"]}}}`)
	before, _ := json.Marshal(in)
	cleanSchema(in)
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Errorf("input changed: %s -> %s", before, after)
	}
}

// normJSON round-trips v through JSON so maps built in Go compare equal to
// maps decoded from JSON text.
func normJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
