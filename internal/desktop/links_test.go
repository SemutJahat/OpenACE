package desktop

import "testing"

func TestIsAppURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://127.0.0.1:7878/x", true},
		{"http://127.0.0.1:7878/", true},
		{"http://127.0.0.1:7878", true},
		{"http://localhost:7878/productions/1?tab=a#b", true},
		{"http://127.0.0.1:7879/x", false},
		{"http://127.0.0.1/x", false},
		{"https://127.0.0.1:7878/x", false},
		{"https://accounts.google.com/o/oauth2/auth", false},
		{"http://evil.example:7878/", false},
		{"http://user@127.0.0.1:7878/", false},
		{"file:///etc/passwd", false},
		{"::not a url", false},
	}
	for _, c := range cases {
		if got := IsAppURL(c.url, 7878); got != c.want {
			t.Errorf("IsAppURL(%q, 7878) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestIsExternalURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://accounts.google.com/", true},
		{"http://example.com/a", true},
		{"mailto:owner@example.com", true},
		{"file:///Applications/Calculator.app", false},
		{"javascript:alert(1)", false},
		{"blob:http://127.0.0.1:7878/abc", false},
		{"https://", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsExternalURL(c.url); got != c.want {
			t.Errorf("IsExternalURL(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}
