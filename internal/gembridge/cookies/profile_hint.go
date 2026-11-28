package cookies

// Pure helpers kept from upstream chrome_sqlite.go (dropped); used by gemini.SetProvenance.

import (
	"os"
	"path/filepath"
	"strings"
)

func isKnownBrowser(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "chrome", "chromium", "brave", "edge", "vivaldi", "arc":
		return true
	default:
		return false
	}
}

func expandPercentEnv(s string) string {
	if !strings.ContainsRune(s, '%') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		relStart := strings.IndexByte(s[i:], '%')
		if relStart < 0 {
			b.WriteString(s[i:])
			break
		}
		start := i + relStart
		b.WriteString(s[i:start])
		relEnd := strings.IndexByte(s[start+1:], '%')
		if relEnd < 0 {
			b.WriteString(s[start:])
			break
		}
		end := start + 1 + relEnd
		key := s[start+1 : end]
		if key != "" {
			if val := os.Getenv(key); val != "" {
				b.WriteString(val)
				i = end + 1
				continue
			}
		}
		b.WriteString(s[start : end+1])
		i = end + 1
	}
	return b.String()
}

func normalizeInputPath(raw string) string {
	p := strings.TrimSpace(raw)
	p = strings.Trim(p, `"'`)
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = expandPercentEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	for len(p) > 1 && (strings.HasSuffix(p, "/") || strings.HasSuffix(p, `\`)) {
		if len(p) == 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
			break
		}
		p = p[:len(p)-1]
	}
	return p
}

func ParseProfileHint(nameOrPath string) (browser, profileDir string) {
	p := normalizeInputPath(nameOrPath)
	if p == "" {
		return "", ""
	}
	lower := strings.ToLower(p)
	if isKnownBrowser(lower) {
		return lower, "Default"
	}
	if idx := strings.IndexByte(p, ':'); idx > 1 && isKnownBrowser(p[:idx]) {
		return strings.ToLower(strings.TrimSpace(p[:idx])), strings.TrimSpace(p[idx+1:])
	}
	switch {
	case strings.Contains(lower, "brave"):
		browser = "brave"
	case strings.Contains(lower, "edge"):
		browser = "edge"
	case strings.Contains(lower, "vivaldi"):
		browser = "vivaldi"
	case strings.Contains(lower, "chromium"):
		browser = "chromium"
	case strings.Contains(lower, "chrome"):
		browser = "chrome"
	}
	if browser == "" {
		browser = browserFromDBPath(p)
	}
	if !strings.ContainsAny(p, `/\`) {
		return browser, p
	}
	norm := strings.ReplaceAll(p, `\`, "/")
	parts := strings.Split(strings.TrimRight(norm, "/"), "/")
	for len(parts) > 0 {
		last := strings.ToLower(parts[len(parts)-1])
		if last == "cookies" || last == "network" || strings.HasSuffix(last, ".sqlite") {
			parts = parts[:len(parts)-1]
			continue
		}
		break
	}
	if len(parts) == 0 {
		return browser, ""
	}
	last := parts[len(parts)-1]
	lastLower := strings.ToLower(last)
	if lastLower == "default" || strings.HasPrefix(lastLower, "profile ") || strings.HasPrefix(lastLower, "profile_") {
		return browser, last
	}
	if len(parts) >= 2 {
		parentLower := strings.ToLower(parts[len(parts)-2])
		if parentLower == "user data" || parentLower == "google-chrome" || parentLower == "chromium" || parentLower == "brave-browser" || parentLower == "microsoft-edge" || parentLower == "vivaldi" {
			return browser, last
		}
	}
	return browser, ""
}

// FindBrowserCookieDB resolves a browser name, profile name, profile directory, or file path
// to an existing SQLite Cookie DB.

func browserFromDBPath(dbPath string) string {
	// Backslashes are normalised explicitly: filepath.ToSlash is a no-op for
	// Windows-style paths on non-Windows hosts, and callers may pass either.
	s := strings.ReplaceAll(strings.ToLower(dbPath), `\`, "/")
	s = "/" + strings.TrimPrefix(s, "/")
	has := func(marker string) bool { return strings.Contains(s, marker) }
	switch {
	// Arc ships as "TheBrowserCompany.Arc_*" on Windows and stores its profile
	// under "Application Support/Arc/User Data" on macOS.
	case has("/thebrowsercompany.arc_"), has("/application support/arc/"), has("/local/arc/"):
		return "arc"
	case has("/bravesoftware/"), has("/brave-browser/"):
		return "brave"
	case has("/microsoft edge/"), has("/microsoft-edge/"):
		return "edge"
	case has("/vivaldi/"):
		return "vivaldi"
	case has("/opera software/"), has("/opera/"):
		return "opera"
	case has("/chromium/"):
		return "chromium"
	case has("/google/chrome/"), has("/google-chrome/"):
		return "chrome"
	}
	return ""
}

// keychainServicesFor returns the macOS Keychain services worth trying for a
// cookie database. A recognised profile only queries its own browser; an
// unrecognised path falls back to every known Chromium fork.
