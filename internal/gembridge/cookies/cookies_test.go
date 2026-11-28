package cookies

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	"openace/internal/gembridge/transport"
)

type stubCookieDoer struct {
	fn func(req *fhttp.Request) (*fhttp.Response, error)
}

func (d *stubCookieDoer) Do(req *fhttp.Request) (*fhttp.Response, error) {
	return d.fn(req)
}

func (d *stubCookieDoer) CloseIdleConnections() {}

func TestAbsorbSetCookieAndSAPISIDHash(t *testing.T) {
	initial := "SID=s1; SAPISID=sap1; __Secure-1PSID=p1; __Secure-1PSIDTS=old_ts"
	merged, changed := AbsorbSetCookie(initial, []string{
		"__Secure-1PSIDTS=new_ts; Path=/; Secure; HttpOnly",
		"UNRELATED_COOKIE=ignore_me; Path=/",
	})
	if !changed {
		t.Fatal("expected changed=true when __Secure-1PSIDTS rotated")
	}
	if !strings.Contains(merged, "__Secure-1PSIDTS=new_ts") || strings.Contains(merged, "UNRELATED_COOKIE") {
		t.Fatalf("unexpected merged header: %s", merged)
	}

	hash := SAPISIDHash(merged, "https://gemini.google.com")
	if !strings.HasPrefix(hash, "SAPISIDHASH ") || len(hash) < 50 {
		t.Fatalf("unexpected SAPISIDHASH: %s", hash)
	}
}

func TestDualPathCookieRotator(t *testing.T) {
	var seenBodies []string
	var seenURLs []string
	doer := &stubCookieDoer{
		fn: func(req *fhttp.Request) (*fhttp.Response, error) {
			seenURLs = append(seenURLs, req.URL.String())
			if req.Body != nil {
				b, _ := io.ReadAll(req.Body)
				seenBodies = append(seenBodies, string(b))
			}
			if strings.Contains(req.URL.Path, "RotateCookiesPage") {
				return &fhttp.Response{
					StatusCode: 200,
					Header:     fhttp.Header{},
					Body:       io.NopCloser(strings.NewReader(`<script>init('rot_id_999', 1, 540)</script>`)),
				}, nil
			}
			// RotateCookies POST
			lastBody := ""
			if len(seenBodies) > 0 {
				lastBody = seenBodies[len(seenBodies)-1]
			}
			if strings.HasPrefix(lastBody, "[000,") {
				return &fhttp.Response{
					StatusCode: 200,
					Header: fhttp.Header{
						"Set-Cookie": []string{"__Secure-1PSIDTS=fresh_psidts; Path=/; Secure; HttpOnly"},
					},
					Body: io.NopCloser(strings.NewReader("[]")),
				}, nil
			}
			return &fhttp.Response{
				StatusCode: 200,
				Header: fhttp.Header{
					"Set-Cookie": []string{"__Secure-1PSIDCC=fresh_psidcc; Path=/; Secure; HttpOnly"},
				},
				Body: io.NopCloser(strings.NewReader("[]")),
			}, nil
		},
	}

	sc, err := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
	if err != nil {
		t.Fatalf("NewStealthClient: %v", err)
	}

	rot := NewRotator()
	initial := "SAPISID=sap; __Secure-1PSID=psid; __Secure-1PSIDTS=old_ts; __Secure-1PSIDCC=old_cc"
	// Call 1 uses primary [000,"-0000000000000000000"] path
	res, err := rot.RotateAccount(context.Background(), "acct1", initial, sc)
	if err != nil {
		t.Fatalf("RotateAccount primary failed: %v", err)
	}
	if !res.Rotated || res.Status != 200 || !strings.Contains(res.CookieHeader, "__Secure-1PSIDTS=fresh_psidts") {
		t.Fatalf("expected primary PSIDTS rotation, got: %+v", res)
	}
	// Call 2 within 60s returns early without hitting /RotateCookies or fallback 658.
	res2, err := rot.RotateAccount(context.Background(), "acct1", res.CookieHeader, sc)
	if err != nil {
		t.Fatalf("RotateAccount cooldown call failed: %v", err)
	}
	if res2.Rotated || res2.Status != 0 || len(seenBodies) != 1 {
		t.Fatalf("expected cooldown early return with no second POST, got res2=%+v seenBodies=%v", res2, seenBodies)
	}
	// After Forget(), if primary subset is empty, rotation falls back to the 658 iframe path.
	rot.Forget("acct1")
	res3, err := rot.RotateAccount(context.Background(), "acct1", "", sc)
	if err != nil {
		t.Fatalf("RotateAccount fallback failed: %v", err)
	}
	if !res3.Rotated || !strings.Contains(res3.CookieHeader, "__Secure-1PSIDCC=fresh_psidcc") {
		t.Fatalf("expected fallback PSIDCC rotation when primary skipped, got: %+v", res3)
	}
	if len(seenBodies) != 2 || seenBodies[0] != `[000,"-0000000000000000000"]` || seenBodies[1] != `[658,"rot_id_999"]` {
		t.Fatalf("unexpected RotateCookies POST bodies: %v", seenBodies)
	}
}

func TestSaveAndLoadAccountFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "acct.json")
	rec := CredentialFile{
		Name:    "acct",
		Email:   "acct@gmail.com",
		Cookies: "SAPISID=123",
		AT:      "SNlM0e_tok",
		BL:      "boq_123",
	}
	mtime, err := SaveCredentialFile(path, rec)
	if err != nil || mtime <= 0 {
		t.Fatalf("SaveCredentialFile failed: mtime=%d err=%v", mtime, err)
	}
	loaded, mtime2, err := LoadAccountFile(path)
	if err != nil || mtime2 <= 0 {
		t.Fatalf("LoadAccountFile failed: %v", err)
	}
	if loaded.Email != "acct@gmail.com" || loaded.AT != "SNlM0e_tok" {
		t.Fatalf("unexpected loaded record: %+v", loaded)
	}
	st, _ := os.Stat(path)
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("expected mode 0600, got %o", st.Mode().Perm())
	}
}

func TestParseProfileHint(t *testing.T) {
	cases := []struct {
		in          string
		wantBrowser string
		wantProfile string
	}{
		{`C:\Users\alice\AppData\Local\Google\Chrome\User Data\Profile 4`, "chrome", "Profile 4"},
		{`C:\Users\alice\AppData\Local\Google\Chrome\User Data\Profile 4\Network\Cookies`, "chrome", "Profile 4"},
		{`/home/alice/.config/BraveSoftware/Brave-Browser/Profile 2`, "brave", "Profile 2"},
		{`Profile 4`, "", "Profile 4"},
		{`chrome:Profile 4`, "chrome", "Profile 4"},
		{`edge`, "edge", "Default"},
	}
	for _, tc := range cases {
		b, p := ParseProfileHint(tc.in)
		if b != tc.wantBrowser || p != tc.wantProfile {
			t.Errorf("ParseProfileHint(%q) = (%q, %q), want (%q, %q)", tc.in, b, p, tc.wantBrowser, tc.wantProfile)
		}
	}
}

func TestAbsorbSetCookieDeletion(t *testing.T) {
	initial := "SID=s1; SAPISID=sap1; __Secure-1PSID=p1; __Secure-1PSIDTS=old_ts; SIDCC=old_cc; __Secure-3PSIDCC=old_3cc"
	merged, changed := AbsorbSetCookie(initial, []string{
		"__Secure-1PSIDTS=; Max-Age=0; Path=/; Secure; HttpOnly",
		"SIDCC=deleted; Path=/",
		"__Secure-3PSIDCC=stale_val; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Path=/",
	})
	if !changed {
		t.Fatal("expected changed=true on cookie deletion")
	}
	if strings.Contains(merged, "__Secure-1PSIDTS=") || strings.Contains(merged, "SIDCC=") || strings.Contains(merged, "__Secure-3PSIDCC=") {
		t.Fatalf("expected deleted cookies removed from canonical header, got: %s", merged)
	}
	if !strings.Contains(merged, "SID=s1") || !strings.Contains(merged, "SAPISID=sap1") {
		t.Fatalf("expected remaining cookies preserved, got: %s", merged)
	}
}

func TestParseProfileHint_Arc(t *testing.T) {
	cases := []struct {
		in          string
		wantBrowser string
		wantProfile string
	}{
		{"/Users/alice/Library/Application Support/Arc/User Data/Default", "arc", "Default"},
		{"/Users/alice/Library/Application Support/Arc/User Data/Default/Network/Cookies", "arc", "Default"},
		{`C:\Users\alice\AppData\Local\Packages\TheBrowserCompany.Arc_abc123\LocalCache\Local\Arc\User Data\Default`, "arc", "Default"},
		{`C:\Users\alice\AppData\Local\Packages\TheBrowserCompany.Arc_abc123\LocalCache\Local\Arc\User Data\Profile 2\Network\Cookies`, "arc", "Profile 2"},
		{"arc", "arc", "Default"},
		{"arc:Profile 3", "arc", "Profile 3"},
	}
	for _, tc := range cases {
		b, p := ParseProfileHint(tc.in)
		if b != tc.wantBrowser || p != tc.wantProfile {
			t.Errorf("ParseProfileHint(%q) = (%q, %q), want (%q, %q)", tc.in, b, p, tc.wantBrowser, tc.wantProfile)
		}
	}
}

func TestBrowserFromDBPath(t *testing.T) {
	cases := map[string]string{
		"/Users/a/Library/Application Support/Arc/User Data/Default/Network/Cookies":                                       "arc",
		`C:\Users\a\AppData\Local\Packages\TheBrowserCompany.Arc_x\LocalCache\Local\Arc\User Data\Default\Network\Cookies`: "arc",
		"/home/a/.config/google-chrome/Default/Cookies":                                                                    "chrome",
		"/home/a/.config/BraveSoftware/Brave-Browser/Default/Cookies":                                                      "brave",
		"/home/a/.config/chromium/Default/Cookies":                                                                         "chromium",
		"/tmp/unknown/Cookies": "",
	}
	for in, want := range cases {
		if got := browserFromDBPath(in); got != want {
			t.Errorf("browserFromDBPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRotateAccount_NoDoublePOSTOnTerminalStatus(t *testing.T) {
	for _, status := range []int{200, 401, 403, 429} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			var postCount, pageCount atomic.Int32
			doer := &stubCookieDoer{
				fn: func(req *fhttp.Request) (*fhttp.Response, error) {
					if strings.Contains(req.URL.Path, "RotateCookiesPage") {
						pageCount.Add(1)
						return &fhttp.Response{
							StatusCode: 200,
							Header:     fhttp.Header{},
							Body:       io.NopCloser(strings.NewReader(`<script>init('rot_id', 1, 540)</script>`)),
						}, nil
					}
					postCount.Add(1)
					return &fhttp.Response{
						StatusCode: status,
						Header:     fhttp.Header{},
						Body:       io.NopCloser(strings.NewReader("[]")),
					}, nil
				},
			}
			sc, err := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
			if err != nil {
				t.Fatalf("NewStealthClient: %v", err)
			}
			rot := NewRotator()
			res, err := rot.RotateAccount(context.Background(), "acct-term", "SAPISID=sap; __Secure-1PSID=psid; __Secure-1PSIDTS=ts", sc)
			if err != nil {
				t.Fatalf("RotateAccount: %v", err)
			}
			if res.Status != status {
				t.Fatalf("res.Status = %d, want %d (must not be masked by second POST)", res.Status, status)
			}
			if postCount.Load() != 1 || pageCount.Load() != 0 {
				t.Fatalf("expected exactly 1 POST and 0 RotateCookiesPage GETs, got post=%d page=%d", postCount.Load(), pageCount.Load())
			}
		})
	}
}

func TestRotateAccount_FallbackOn5xxOrErrorAndConcurrentRaceFree(t *testing.T) {
	t.Run("500_falls_back_to_iframe", func(t *testing.T) {
		var postCount, pageCount atomic.Int32
		doer := &stubCookieDoer{
			fn: func(req *fhttp.Request) (*fhttp.Response, error) {
				if strings.Contains(req.URL.Path, "RotateCookiesPage") {
					pageCount.Add(1)
					return &fhttp.Response{
						StatusCode: 200,
						Header:     fhttp.Header{},
						Body:       io.NopCloser(strings.NewReader(`<script>init('rot_id_fb', 1, 540)</script>`)),
					}, nil
				}
				n := postCount.Add(1)
				if n == 1 {
					return &fhttp.Response{StatusCode: 500, Header: fhttp.Header{}, Body: io.NopCloser(strings.NewReader("err"))}, nil
				}
				return &fhttp.Response{
					StatusCode: 200,
					Header:     fhttp.Header{"Set-Cookie": []string{"SIDCC=fb_sidcc; Path=/; Secure"}},
					Body:       io.NopCloser(strings.NewReader("[]")),
				}, nil
			},
		}
		sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
		res, err := NewRotator().RotateAccount(context.Background(), "acct-500", "SAPISID=sap; __Secure-1PSID=psid", sc)
		if err != nil {
			t.Fatalf("RotateAccount: %v", err)
		}
		if !res.Rotated || res.Status != 200 || !strings.Contains(res.CookieHeader, "SIDCC=fb_sidcc") {
			t.Fatalf("expected fallback rotation to succeed, got %+v", res)
		}
		if postCount.Load() != 2 || pageCount.Load() != 1 {
			t.Fatalf("expected 2 POSTs + 1 page GET, got post=%d page=%d", postCount.Load(), pageCount.Load())
		}
	})

	t.Run("network_error_falls_back_to_iframe", func(t *testing.T) {
		var postCount atomic.Int32
		doer := &stubCookieDoer{
			fn: func(req *fhttp.Request) (*fhttp.Response, error) {
				if strings.Contains(req.URL.Path, "RotateCookiesPage") {
					return &fhttp.Response{
						StatusCode: 200,
						Header:     fhttp.Header{},
						Body:       io.NopCloser(strings.NewReader(`<script>init('rot_id_err', 1, 540)</script>`)),
					}, nil
				}
				if postCount.Add(1) == 1 {
					return nil, fmt.Errorf("transient dial error")
				}
				return &fhttp.Response{
					StatusCode: 200,
					Header:     fhttp.Header{"Set-Cookie": []string{"__Secure-1PSIDCC=fb_cc; Path=/; Secure"}},
					Body:       io.NopCloser(strings.NewReader("[]")),
				}, nil
			},
		}
		sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
		res, err := NewRotator().RotateAccount(context.Background(), "acct-err", "SAPISID=sap; __Secure-1PSID=psid", sc)
		if err != nil || !res.Rotated {
			t.Fatalf("expected fallback rotation after error, got res=%+v err=%v", res, err)
		}
	})

	t.Run("concurrent_rotate_race_free", func(t *testing.T) {
		doer := &stubCookieDoer{
			fn: func(req *fhttp.Request) (*fhttp.Response, error) {
				if strings.Contains(req.URL.Path, "RotateCookiesPage") {
					return &fhttp.Response{
						StatusCode: 200,
						Header:     fhttp.Header{},
						Body:       io.NopCloser(strings.NewReader(`<script>init('rot_race', 1, 540)</script>`)),
					}, nil
				}
				return &fhttp.Response{
					StatusCode: 200,
					Header:     fhttp.Header{"Set-Cookie": []string{"__Secure-1PSIDTS=ts_ok; Path=/; Secure"}},
					Body:       io.NopCloser(strings.NewReader("[]")),
				}, nil
			},
		}
		sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
		rot := NewRotator()
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for range 10 {
					_, _ = rot.RotateAccount(context.Background(), fmt.Sprintf("acct-%d", id%2), "SAPISID=sap; __Secure-1PSID=psid", sc)
				}
			}(i)
		}
		wg.Wait()
	})
	t.Run("subsecond_fallback_interval_clamps_to_60s", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			sec  string
			want time.Duration
		}{
			{"half_second", "0.5", 60 * time.Second},
			{"tiny_fraction", "0.0000000001", 60 * time.Second},
			{"huge_overflow", "99999999999999999", 3600 * time.Second},
		} {
			t.Run(tc.name, func(t *testing.T) {
				doer := &stubCookieDoer{
					fn: func(req *fhttp.Request) (*fhttp.Response, error) {
						if strings.Contains(req.URL.Path, "RotateCookiesPage") {
							return &fhttp.Response{
								StatusCode: 200,
								Header:     fhttp.Header{},
								Body:       io.NopCloser(strings.NewReader(fmt.Sprintf(`<script>init('rot_clamp', 1, %s)</script>`, tc.sec))),
							}, nil
						}
						return &fhttp.Response{
							StatusCode: 502,
							Header:     fhttp.Header{},
							Body:       io.NopCloser(strings.NewReader("bad gateway")),
						}, nil
					},
				}
				sc, err := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
				if err != nil {
					t.Fatalf("NewStealthClient: %v", err)
				}
				res, err := NewRotator().RotateAccount(context.Background(), "acct-clamp-"+tc.name, "SAPISID=sap; __Secure-1PSID=psid", sc)
				if err != nil {
					t.Fatalf("RotateAccount: %v", err)
				}
				if res.NextInterval != tc.want {
					t.Fatalf("init(..., %s): NextInterval = %v, want %v", tc.sec, res.NextInterval, tc.want)
				}
			})
		}
	})
}

func TestSaveCredentialFilePreservesAuthUser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secondary.json")
	if _, err := SaveCredentialFile(path, CredentialFile{
		Name:     "secondary",
		Email:    "sec@example.com",
		Cookies:  "SAPISID=s1",
		AuthUser: 2,
	}); err != nil {
		t.Fatalf("initial SaveCredentialFile: %v", err)
	}
	if _, err := SaveCredentialFile(path, CredentialFile{
		Name:    "secondary",
		Email:   "sec@example.com",
		Cookies: "SAPISID=s2",
	}); err != nil {
		t.Fatalf("overwrite SaveCredentialFile: %v", err)
	}
	loaded, _, err := LoadAccountFile(path)
	if err != nil {
		t.Fatalf("LoadAccountFile: %v", err)
	}
	if loaded.AuthUser != 2 || loaded.Cookies != "SAPISID=s2" {
		t.Fatalf("expected AuthUser=2 preserved and Cookies updated, got %+v", loaded)
	}
}

func TestExpandPercentEnv_SinglePass(t *testing.T) {
	t.Setenv("SELF_LOOP", "%SELF_LOOP%")
	t.Setenv("MUT_A", "%MUT_B%")
	t.Setenv("MUT_B", "%MUT_A%")
	t.Setenv("DIR_VAR", "/tmp/%NESTED%")
	t.Setenv("NESTED", "should_not_expand")
	t.Setenv("GOOD_VAR", "ok")

	cases := []struct {
		in   string
		want string
	}{
		{"%SELF_LOOP%/Cookies", "%SELF_LOOP%/Cookies"},
		{"%MUT_A%/Cookies", "%MUT_B%/Cookies"},
		{"%DIR_VAR%/Cookies", "/tmp/%NESTED%/Cookies"},
		{"100%%/%GOOD_VAR%", "100%%/" + "ok"},
		{"%MISSING_VAR%/%GOOD_VAR%", "%MISSING_VAR%/ok"},
		{"%UNCLOSED", "%UNCLOSED"},
	}
	for _, tc := range cases {
		if got := expandPercentEnv(tc.in); got != tc.want {
			t.Errorf("expandPercentEnv(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRotateAccount_Non200IgnoresSetCookieAndDeletions(t *testing.T) {
	initial := "SID=s1; SAPISID=sap1; __Secure-1PSID=p1; __Secure-1PSIDTS=ts1; SIDCC=cc1"
	for _, status := range []int{401, 403, 429} {
		t.Run(fmt.Sprintf("primary_%d", status), func(t *testing.T) {
			doer := &stubCookieDoer{
				fn: func(req *fhttp.Request) (*fhttp.Response, error) {
					return &fhttp.Response{
						StatusCode: status,
						Header: fhttp.Header{
							"Set-Cookie": []string{
								"__Secure-1PSIDTS=; Max-Age=0; Path=/; Secure",
								"SIDCC=deleted; Path=/",
							},
						},
						Body: io.NopCloser(strings.NewReader("[]")),
					}, nil
				},
			}
			sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
			res, err := NewRotator().RotateAccount(context.Background(), "acct-non200", initial, sc)
			if err != nil {
				t.Fatalf("RotateAccount: %v", err)
			}
			if res.Status != status || res.Rotated || len(res.SetCookies) != 0 {
				t.Fatalf("expected Status=%d Rotated=false SetCookies=nil, got %+v", status, res)
			}
			if res.CookieHeader != initial {
				t.Fatalf("essential cookies modified on %d: got %q", status, res.CookieHeader)
			}
		})

		t.Run(fmt.Sprintf("fallback_post_%d", status), func(t *testing.T) {
			var posts atomic.Int32
			doer := &stubCookieDoer{
				fn: func(req *fhttp.Request) (*fhttp.Response, error) {
					if strings.Contains(req.URL.Path, "RotateCookiesPage") {
						return &fhttp.Response{
							StatusCode: 200,
							Header:     fhttp.Header{"Set-Cookie": []string{"__Secure-1PSIDCC=page_cc; Path=/; Secure"}},
							Body:       io.NopCloser(strings.NewReader(`<script>init('rot_fb', 1, 540)</script>`)),
						}, nil
					}
					if posts.Add(1) == 1 {
						return &fhttp.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("err"))}, nil
					}
					return &fhttp.Response{
						StatusCode: status,
						Header: fhttp.Header{
							"Set-Cookie": []string{"__Secure-1PSIDTS=; Max-Age=0; Path=/; Secure"},
						},
						Body: io.NopCloser(strings.NewReader("[]")),
					}, nil
				},
			}
			sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
			res, err := NewRotator().RotateAccount(context.Background(), "acct-fb-non200", initial, sc)
			if err != nil {
				t.Fatalf("RotateAccount: %v", err)
			}
			if res.Status != status || res.Rotated || len(res.SetCookies) != 0 || res.CookieHeader != initial {
				t.Fatalf("expected fallback non-200 not to absorb/rotate, got %+v", res)
			}
		})
	}
}

func TestRotateAccount_200DeletionOnlyNotRotated(t *testing.T) {
	initial := "SID=s1; SAPISID=sap1; __Secure-1PSID=p1; __Secure-1PSIDTS=ts1; SIDCC=cc1"
	doer := &stubCookieDoer{
		fn: func(req *fhttp.Request) (*fhttp.Response, error) {
			return &fhttp.Response{
				StatusCode: 200,
				Header:     fhttp.Header{"Set-Cookie": []string{"SIDCC=; Max-Age=0; Path=/; Secure"}},
				Body:       io.NopCloser(strings.NewReader("[]")),
			}, nil
		},
	}
	sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
	res, err := NewRotator().RotateAccount(context.Background(), "acct-del200", initial, sc)
	if err != nil {
		t.Fatalf("RotateAccount: %v", err)
	}
	if res.Rotated {
		t.Fatalf("deletion-only 200 must not report Rotated=true: %+v", res)
	}
}

func TestRotateAccount_FallbackPostErrorAndPage401Status(t *testing.T) {
	t.Run("fallback_post_error_returned", func(t *testing.T) {
		var posts atomic.Int32
		doer := &stubCookieDoer{
			fn: func(req *fhttp.Request) (*fhttp.Response, error) {
				if strings.Contains(req.URL.Path, "RotateCookiesPage") {
					return &fhttp.Response{
						StatusCode: 200,
						Body:       io.NopCloser(strings.NewReader(`<script>init('rot_err', 1, 540)</script>`)),
					}, nil
				}
				if posts.Add(1) == 1 {
					return &fhttp.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("err"))}, nil
				}
				return nil, fmt.Errorf("fallback post dial failure")
			},
		}
		sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
		_, err := NewRotator().RotateAccount(context.Background(), "acct-posterr", "SAPISID=sap", sc)
		if err == nil || !strings.Contains(err.Error(), "fallback post dial failure") {
			t.Fatalf("expected fallback postErr returned, got %v", err)
		}
	})

	for _, pageStatus := range []int{401, 403} {
		t.Run(fmt.Sprintf("fallback_page_%d_updates_status", pageStatus), func(t *testing.T) {
			doer := &stubCookieDoer{
				fn: func(req *fhttp.Request) (*fhttp.Response, error) {
					if strings.Contains(req.URL.Path, "RotateCookiesPage") {
						return &fhttp.Response{
							StatusCode: pageStatus,
							Header:     fhttp.Header{"Set-Cookie": []string{"__Secure-1PSIDTS=; Max-Age=0"}},
							Body:       io.NopCloser(strings.NewReader("denied")),
						}, nil
					}
					return &fhttp.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("err"))}, nil
				},
			}
			sc, _ := transport.NewStealthClient(transport.ClientConfig{CustomDoer: doer})
			res, err := NewRotator().RotateAccount(context.Background(), "acct-pageauth", "SAPISID=sap; __Secure-1PSIDTS=ts1", sc)
			if err != nil {
				t.Fatalf("RotateAccount: %v", err)
			}
			if res.Status != pageStatus || res.Rotated {
				t.Fatalf("expected Status=%d Rotated=false, got %+v", pageStatus, res)
			}
		})
	}
}

func TestDomainScoringAndNonGoogleFilter(t *testing.T) {
	payload := `[
		{"name":"SAPISID","value":"evil_sap","domain":".evilgoogle.com"},
		{"name":"SAPISID","value":"sub_sap","domain":"accounts.google.com"},
		{"name":"SAPISID","value":"root_sap","domain":".google.com"},
		{"name":"OSID","value":"root_osid","domain":".google.com"},
		{"name":"OSID","value":"gemini_osid","domain":"gemini.google.com"},
		{"name":"__Secure-OSID","value":"gemini_sosid","domain":"gemini.google.com"},
		{"name":"__Secure-OSID","value":"root_sosid","domain":".google.com"},
		{"name":"LSID","value":"root_lsid","domain":".google.com"},
		{"name":"LSID","value":"acct_lsid","domain":"accounts.google.com"},
		{"name":"__Host-1PLSID","value":"acct_1plsid","domain":"accounts.google.com"},
		{"name":"ACCOUNT_CHOOSER","value":"acct_chooser","domain":"accounts.google.com"},
		{"name":"SID","value":"evil_sid","domain":"notgoogle.com"}
	]`
	hdr, _, err := ParseImportPayload(payload)
	if err != nil {
		t.Fatalf("ParseImportPayload: %v", err)
	}
	m := ParseHeader(hdr)
	if m["SAPISID"] != "root_sap" {
		t.Fatalf("expected .google.com SAPISID, got %q", m["SAPISID"])
	}
	if m["OSID"] != "gemini_osid" || m["__Secure-OSID"] != "gemini_sosid" {
		t.Fatalf("expected gemini.google.com OSID/__Secure-OSID, got OSID=%q __Secure-OSID=%q", m["OSID"], m["__Secure-OSID"])
	}
	if m["LSID"] != "acct_lsid" || m["__Host-1PLSID"] != "acct_1plsid" || m["ACCOUNT_CHOOSER"] != "acct_chooser" {
		t.Fatalf("expected accounts.google.com LSID/__Host-1PLSID/ACCOUNT_CHOOSER, got %+v", m)
	}
	if m["SID"] != "" {
		t.Fatalf("expected non-.google.com SID skipped, got %q", m["SID"])
	}
}

func TestIsCookieDeletion_DateLayouts(t *testing.T) {
	now := time.Now()
	for _, exp := range []string{
		"Thu, 01-Jan-1970 00:00:00 GMT",
		"Thursday, 01-Jan-1970 00:00:00 GMT",
		"Thu, 01-Jan-70 00:00:00 GMT",
		`"Thu, 01-Jan-1970 00:00:00 GMT"`,
	} {
		if !isCookieDeletion("val", "Expires="+exp+"; Path=/", now) {
			t.Errorf("expected Expires=%s to be detected as deletion", exp)
		}
	}
	future := now.Add(24 * time.Hour).UTC().Format("Mon, 02-Jan-2006 15:04:05 MST")
	if isCookieDeletion("val", "Expires="+future+"; Path=/", now) {
		t.Errorf("expected future Expires=%s NOT to be deletion", future)
	}
}
