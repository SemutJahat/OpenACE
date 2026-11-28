package gemini

import "testing"

// TestMediaURLUserContentHosts: any https host under .usercontent.google.com is
// a media origin (Google redirects generated images to work.fife.…); look-alikes
// and plain http stay rejected.
func TestMediaURLUserContentHosts(t *testing.T) {
	for _, ok := range []string{
		"https://work.fife.usercontent.google.com/rd-gg-dl/x",
		"https://contribution.usercontent.google.com/download?c=1",
		"https://lh3.googleusercontent.com/gg-dl/x",
	} {
		if _, got := mediaURL(ok, nil); !got {
			t.Errorf("%s should be allowed", ok)
		}
	}
	for _, bad := range []string{
		"https://usercontent.google.com.evil.com/x",
		"https://evilusercontent.google.com/x",
		"http://work.fife.usercontent.google.com/x",
		"https://user@work.fife.usercontent.google.com/x",
		"https://work.fife.usercontent.google.com:8443/x",
		"https://www.google.com/x",
		"https://accounts.google.com/x",
	} {
		if _, got := mediaURL(bad, nil); got {
			t.Errorf("%s should be rejected", bad)
		}
	}
}
