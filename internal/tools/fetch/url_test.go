package fetch

import "testing"

func TestAllowedURL(t *testing.T) {
	ok := map[string]string{
		"https://www.youtube.com/watch?v=abc":         "https://www.youtube.com/watch?v=abc",
		"  https://youtu.be/abc  ":                    "https://youtu.be/abc",
		"http://m.youtube.com/shorts/abc":             "http://m.youtube.com/shorts/abc",
		"https://youtube.com/watch?v=abc&list=PL1":    "https://youtube.com/watch?v=abc&list=PL1",
		"HTTPS://WWW.YouTube.com/watch?v=abc":         "https://www.youtube.com/watch?v=abc",
		"https://www.tiktok.com/@u/video/123":         "https://www.tiktok.com/@u/video/123",
		"https://tiktok.com/@u/video/123":             "https://tiktok.com/@u/video/123",
		"https://m.tiktok.com/v/123":                  "https://m.tiktok.com/v/123",
		"https://vm.tiktok.com/ZMabc/":                "https://vm.tiktok.com/ZMabc/",
		"https://vt.tiktok.com/ZSabc/":                "https://vt.tiktok.com/ZSabc/",
		"https://www.instagram.com/reel/Cabc/":        "https://www.instagram.com/reel/Cabc/",
		"https://instagram.com/p/Cabc/":               "https://instagram.com/p/Cabc/",
		"https://www.youtube.com./watch?v=abc":        "",
		"https://www.youtube.com/watch?v=abc#t=10":    "https://www.youtube.com/watch?v=abc#t=10",
		"https://www.youtube.com/watch?v=-abc":        "https://www.youtube.com/watch?v=-abc",
		"https://www.youtube.com/watch?v=a%20b":       "https://www.youtube.com/watch?v=a%20b",
		"https://www.instagram.com/stories/user/123/": "https://www.instagram.com/stories/user/123/",
	}
	for in, want := range ok {
		got, err := AllowedURL(in)
		if want == "" {
			if err == nil {
				t.Errorf("AllowedURL(%q) = %q, want error", in, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("AllowedURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"",
		"-x",
		"--exec=rm -rf /",
		"youtube.com/watch?v=abc",
		"//youtube.com/watch?v=abc",
		"https://youtube.com.evil.test/watch?v=abc",
		"https://evil.test/youtube.com",
		"https://notyoutube.com/watch?v=abc",
		"https://www.youtube.com@evil.test/x",
		"https://user:pass@www.youtube.com/watch?v=abc",
		"https://www.youtube.com:8080/watch?v=abc",
		"http://127.0.0.1/x",
		"http://localhost/x",
		"http://[::1]/x",
		"file:///etc/passwd",
		"ftp://youtube.com/x",
		"javascript:alert(1)",
		"https:youtube.com/watch",
		"https://music.youtube.com/watch?v=abc",
		"https://www.facebook.com/watch?v=1",
		"https://www.youtube.com/watch?v=abc\n--exec=x",
	}
	for _, in := range bad {
		got, err := AllowedURL(in)
		if err == nil {
			t.Errorf("AllowedURL(%q) = %q, want error", in, got)
			continue
		}
		if err.Error() != "tautan harus dari YouTube, TikTok, atau Instagram" {
			t.Errorf("AllowedURL(%q) error = %q", in, err)
		}
	}
}
