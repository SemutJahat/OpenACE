package agbridge

import (
	"strings"
	"testing"
)

func collect(t *testing.T, in string, max int) ([]chunk, error) {
	t.Helper()
	var got []chunk
	err := readChunks(strings.NewReader(in), max, func(c chunk) error {
		got = append(got, c)
		return nil
	})
	return got, err
}

func TestReadChunksWrapped(t *testing.T) {
	in := `data: {"response":{"candidates":[{"content":{"parts":[{"text":"Hel"}]}}],"responseId":"r1"}}

data: {"response":{"candidates":[{"content":{"parts":[{"text":"lo"},{"functionCall":{"name":"exec","args":{"a":1}}}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"thoughtsTokenCount":2,"totalTokenCount":10}}}

data: [DONE]

data: {"response":{"candidates":[{"content":{"parts":[{"text":"never"}]}}]}}

`
	got, err := collect(t, in, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("chunks = %d, want 2 (stop at [DONE])", len(got))
	}
	if got[0].Parts[0].Text != "Hel" || got[0].ResponseID != "r1" {
		t.Errorf("first = %+v", got[0])
	}
	second := got[1]
	if second.Parts[0].Text != "lo" || second.Parts[1].Call == nil || second.Parts[1].Call.Name != "exec" {
		t.Fatalf("second = %+v", second)
	}
	if a, _ := second.Parts[1].Call.Args["a"].(float64); a != 1 {
		t.Errorf("args = %v", second.Parts[1].Call.Args)
	}
	if second.FinishReason != "STOP" {
		t.Errorf("finish = %q", second.FinishReason)
	}
	if second.Usage == nil || *second.Usage != (usage{5, 3, 2, 0, 10}) {
		t.Errorf("usage = %+v", second.Usage)
	}
}

func TestReadChunksBareAndErrorFrame(t *testing.T) {
	got, err := collect(t, `data: {"candidates":[{"content":{"parts":[{"text":"bare"}]}}]}

data: {"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}

`, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Parts[0].Text != "bare" {
		t.Fatalf("got = %+v", got)
	}
	if got[1].Err == nil || got[1].Err.Status != 429 || got[1].Err.Code != "RESOURCE_EXHAUSTED" {
		t.Errorf("err frame = %+v", got[1].Err)
	}
	if _, err := collect(t, "data: {not json\n\n", 1<<20); err == nil {
		t.Error("malformed line should fail")
	}
}

func TestReadChunksSignatureAndInline(t *testing.T) {
	got, err := collect(t, `data: {"response":{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true,"thoughtSignature":"sig1"},{"functionCall":{"id":"c1","name":"f","args":{}},"thoughtSignature":"sig2"},{"inlineData":{"mimeType":"image/png","data":"QUJD"}}]}}]}}

`, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	p := got[0].Parts
	if len(p) != 3 {
		t.Fatalf("parts = %+v", p)
	}
	if !p[0].Thought || p[0].Signature != "sig1" || p[0].Text != "hmm" {
		t.Errorf("thought part = %+v", p[0])
	}
	if p[1].Call == nil || p[1].Call.ID != "c1" || p[1].Signature != "sig2" {
		t.Errorf("call part = %+v", p[1])
	}
	if p[2].Inline == nil || p[2].Inline.Mime != "image/png" || p[2].Inline.Data != "QUJD" {
		t.Errorf("inline part = %+v", p[2])
	}
}

func TestReadChunksEventCap(t *testing.T) {
	big := `data: {"response":{"candidates":[{"content":{"parts":[{"text":"` + strings.Repeat("x", 200) + `"}]}}]}}` + "\n\n"
	if _, err := collect(t, big, 100); err == nil {
		t.Error("event over the cap should fail")
	}
	if _, err := collect(t, big, 1000); err != nil {
		t.Errorf("event under the cap: %v", err)
	}
}
