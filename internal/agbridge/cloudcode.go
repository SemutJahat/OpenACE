package agbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	cloudProdBase    = "https://daily-cloudcode-pa.googleapis.com"
	cloudSandboxBase = "https://daily-cloudcode-pa.sandbox.googleapis.com"
	defaultManifest  = "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-arm64-mac.yml"
	pinnedVersion    = "2.32.1"
	clientCL         = "963137146"
	freeTier         = "free-tier"
	maxErrorBody     = 1 << 20
	maxJSONBody      = 8 << 20
)

// cloudClient speaks Cloud Code's v1internal RPCs. It is safe for concurrent use.
type cloudClient struct {
	hc          *http.Client
	base        string
	sandbox     string // empty disables failover
	manifestURL string
	pollEvery   time.Duration

	modelTimeout time.Duration // per host, fetchModels
	quotaTimeout time.Duration // per host, quotaSummary

	mu  sync.RWMutex
	ver string
}

// newCloudClient applies production defaults to the unset test hooks.
func newCloudClient(o Options) *cloudClient {
	c := &cloudClient{
		hc: o.httpClient, base: o.cloudBase, sandbox: o.cloudSandbox,
		manifestURL: o.manifestURL, pollEvery: o.pollEvery, ver: pinnedVersion,
		modelTimeout: 3 * time.Second, quotaTimeout: 10 * time.Second,
	}
	if c.hc == nil {
		c.hc = &http.Client{}
	}
	if c.base == "" {
		c.base = cloudProdBase
		if c.sandbox == "" {
			c.sandbox = cloudSandboxBase
		}
	}
	if c.manifestURL == "" {
		c.manifestURL = defaultManifest
	}
	if c.pollEvery <= 0 {
		c.pollEvery = 500 * time.Millisecond
	}
	return c
}

func (c *cloudClient) version() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ver
}

func (c *cloudClient) userAgent() string {
	osType := runtime.GOOS
	if osType != "darwin" && osType != "windows" {
		osType = "linux"
	}
	arch := "amd64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	return fmt.Sprintf("antigravity/hub/%s (aidev_client; os_type=%s; arch=%s; cl=%s)",
		c.version(), osType, arch, clientCL)
}

var (
	semverRe   = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	manifestRe = regexp.MustCompile(`(?m)^version:\s*["']?([^\s"']+)["']?\s*$`)
)

// newerVersion reports whether a is a higher x.y.z than b.
func newerVersion(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x > y
		}
	}
	return false
}

// refreshVersion adopts the auto-updater manifest's version when it is newer.
// Any failure keeps the current version.
func (c *cloudClient) refreshVersion(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.manifestURL, nil)
	if err != nil {
		return
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	m := manifestRe.FindSubmatch(b)
	if m == nil || !semverRe.Match(m[1]) {
		return
	}
	v := string(m[1])
	c.mu.Lock()
	if newerVersion(v, c.ver) {
		c.ver = v
	}
	c.mu.Unlock()
}

func (c *cloudClient) metadata() map[string]string {
	return map[string]string{"ideName": "antigravity", "ideType": "ANTIGRAVITY", "ideVersion": c.version()}
}

// do sends one request and returns the response (2xx) or an *upstreamError.
func (c *cloudClient) do(ctx context.Context, method, url, token, accept string, body []byte, extra map[string]string) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, errors.New("cloud code: bad request")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", c.userAgent())
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		// Keep the cause for classify (timeouts) but drop the URL text.
		var ue interface{ Timeout() bool }
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ue) && ue.Timeout()) {
			return nil, fmt.Errorf("cloud code: request timed out: %w", context.DeadlineExceeded)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errNetwork
	}
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		resp.Body.Close()
		return nil, parseUpstreamError(resp.StatusCode, resp.Header.Clone(), b)
	}
	return resp, nil
}

// call performs a JSON call and returns the body.
func (c *cloudClient) call(ctx context.Context, method, url, token string, body []byte, extra map[string]string) ([]byte, error) {
	resp, err := c.do(ctx, method, url, token, "application/json", body, extra)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBody))
	if err != nil {
		return nil, errors.New("cloud code: read failed")
	}
	return b, nil
}

func (c *cloudClient) rpc(ctx context.Context, base, rpcName, token string, body any, extra map[string]string) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("cloud code: bad request")
	}
	return c.call(ctx, http.MethodPost, base+"/v1internal:"+rpcName, token, b, extra)
}

// shouldFailOver is true for a 429, any 5xx or a transport failure.
func shouldFailOver(err error) bool {
	var ue *upstreamError
	if errors.As(err, &ue) {
		return ue.Status == http.StatusTooManyRequests || ue.Status >= 500
	}
	return true
}

// rpcFailover tries production, then the sandbox host, each attempt with its
// own timeout so a hanging production host still fails over.
func (c *cloudClient) rpcFailover(ctx context.Context, per time.Duration, rpcName, token string, body any, extra map[string]string) ([]byte, error) {
	try := func(base string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, per)
		defer cancel()
		return c.rpc(ctx, base, rpcName, token, body, extra)
	}
	b, err := try(c.base)
	if err != nil && c.sandbox != "" && ctx.Err() == nil && shouldFailOver(err) {
		return try(c.sandbox)
	}
	return b, err
}

type tierRef struct {
	ID string `json:"id"`
}

type loadResp struct {
	Project         json.RawMessage `json:"cloudaicompanionProject"`
	CurrentTier     *tierRef        `json:"currentTier"`
	PaidTier        *tierRef        `json:"paidTier"`
	AllowedTiers    []tierRef       `json:"allowedTiers"`
	IneligibleTiers []struct {
		TierID        string `json:"tierId"`
		ReasonMessage string `json:"reasonMessage"`
		ValidationURL string `json:"validationUrl"`
	} `json:"ineligibleTiers"`
}

func (r loadResp) projectID() string {
	var s string
	if json.Unmarshal(r.Project, &s) == nil {
		return s
	}
	var o struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(r.Project, &o) == nil {
		return o.ID
	}
	return ""
}

func (c *cloudClient) loadCodeAssist(ctx context.Context, token, project string) (loadResp, error) {
	body := map[string]any{"metadata": c.metadata()}
	if project != "" {
		body["cloudaicompanionProject"] = project
	}
	b, err := c.rpc(ctx, c.base, "loadCodeAssist", token, body, nil)
	if err != nil {
		return loadResp{}, err
	}
	var r loadResp
	if json.Unmarshal(b, &r) != nil {
		return loadResp{}, errors.New("cloud code: bad loadCodeAssist answer")
	}
	return r, nil
}

// discoverProject finds the account's Cloud Code project, onboarding the
// account to the free tier when it has none. It returns the project id and
// the tier id.
func (c *cloudClient) discoverProject(ctx context.Context, token string) (project, tier string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	r, err := c.loadCodeAssist(ctx, token, "")
	if err != nil {
		return "", "", err
	}
	// The native client asks again with the project id when the account has
	// a project but no paid tier.
	if id := r.projectID(); id != "" && r.PaidTier == nil {
		if r2, err := c.loadCodeAssist(ctx, token, id); err == nil {
			r = r2
		} else {
			return "", "", err
		}
	}
	allowed := false
	for _, t := range r.AllowedTiers {
		if t.ID == freeTier {
			allowed = true
		}
	}
	if !allowed {
		for _, t := range r.IneligibleTiers {
			if t.TierID == freeTier && t.ReasonMessage != "" {
				msg := t.ReasonMessage
				if t.ValidationURL != "" {
					msg += " (" + t.ValidationURL + ")"
				}
				return "", "", errors.New("cloud code: " + msg)
			}
		}
	}
	if r.CurrentTier == nil {
		if err := c.onboard(ctx, token, r.projectID()); err != nil {
			return "", "", err
		}
		if r, err = c.loadCodeAssist(ctx, token, ""); err != nil {
			return "", "", err
		}
	}
	project = r.projectID()
	if project == "" {
		return "", "", errors.New("cloud code: no project for this account")
	}
	switch {
	case r.PaidTier != nil && r.PaidTier.ID != "":
		tier = r.PaidTier.ID
	case r.CurrentTier != nil && r.CurrentTier.ID != "":
		tier = r.CurrentTier.ID
	default:
		tier = freeTier
	}
	return project, tier, nil
}

type operation struct {
	Done  bool   `json:"done"`
	Name  string `json:"name"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// onboard runs onboardUser and polls the long-running operation until ctx ends.
func (c *cloudClient) onboard(ctx context.Context, token, project string) error {
	body := map[string]any{"tierId": freeTier, "metadata": c.metadata()}
	if project != "" {
		body["cloudaicompanionProject"] = project
	}
	b, err := c.rpc(ctx, c.base, "onboardUser", token, body, nil)
	for {
		if err != nil {
			return err
		}
		var op operation
		if json.Unmarshal(b, &op) != nil {
			return errors.New("cloud code: bad onboarding answer")
		}
		if op.Done {
			if op.Error != nil && op.Error.Message != "" {
				return errors.New("cloud code: onboarding failed")
			}
			return nil
		}
		if op.Name == "" {
			return errors.New("cloud code: onboarding gave no operation")
		}
		select {
		case <-ctx.Done():
			return errors.New("cloud code: onboarding timed out")
		case <-time.After(c.pollEvery):
		}
		b, err = c.call(ctx, http.MethodGet, c.base+"/v1internal/"+op.Name, token, nil, nil)
	}
}

type remoteModel struct {
	ID, Label     string
	ContextWindow int
	MaxOutput     int
	Internal      bool
	Quota         []windowQuota
}

type windowQuota struct {
	Label     string
	Remaining float64 // 0..1, -1 unknown
	ResetAt   time.Time
}

var modelDenyList = map[string]bool{"chat_20706": true, "chat_23310": true, "gemini-2.5-pro": true}

// parseTime reads an RFC3339 string or an epoch number (seconds or ms).
func parseTime(v any) time.Time {
	switch x := v.(type) {
	case string:
		if t, err := time.Parse(time.RFC3339, x); err == nil {
			return t
		}
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return epochTime(f)
		}
	case float64:
		return epochTime(x)
	}
	return time.Time{}
}

func epochTime(f float64) time.Time {
	if f <= 0 {
		return time.Time{}
	}
	if f > 1e12 {
		return time.UnixMilli(int64(f))
	}
	return time.Unix(int64(f), 0)
}

// fraction turns the wire fields into 0..1. A reset time without a fraction
// means exhausted; neither means unknown.
func fraction(frac *float64, reset time.Time) float64 {
	switch {
	case frac != nil:
		return min(max(*frac, 0), 1)
	case !reset.IsZero():
		return 0
	}
	return -1
}

// fetchModels lists the models the account can use, with per-model quota.
func (c *cloudClient) fetchModels(ctx context.Context, token, project string) ([]remoteModel, error) {
	body := map[string]string{}
	if project != "" {
		body["project"] = project
	}
	b, err := c.rpcFailover(ctx, c.modelTimeout, "fetchAvailableModels", token, body, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Models map[string]struct {
			DisplayName     string `json:"displayName"`
			MaxTokens       int    `json:"maxTokens"`
			MaxOutputTokens int    `json:"maxOutputTokens"`
			IsInternal      bool   `json:"isInternal"`
			QuotaInfo       *struct {
				RemainingFraction *float64 `json:"remainingFraction"`
				ResetTime         any      `json:"resetTime"`
			} `json:"quotaInfo"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &resp) != nil {
		return nil, errors.New("cloud code: bad model list")
	}
	var out []remoteModel
	for id, m := range resp.Models {
		// Google lists a model the account may not use with a "-disabled" suffix.
		if modelDenyList[id] || m.IsInternal || strings.HasSuffix(id, "-disabled") {
			continue
		}
		rm := remoteModel{ID: id, Label: m.DisplayName, ContextWindow: m.MaxTokens, MaxOutput: m.MaxOutputTokens}
		if rm.Label == "" {
			rm.Label = id
		}
		if rm.ContextWindow <= 0 {
			rm.ContextWindow = 200000
		}
		if rm.MaxOutput <= 0 {
			rm.MaxOutput = 64000
		}
		if q := m.QuotaInfo; q != nil {
			reset := parseTime(q.ResetTime)
			rm.Quota = []windowQuota{{Remaining: fraction(q.RemainingFraction, reset), ResetAt: reset}}
		}
		out = append(out, rm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type quotaGroup struct {
	Family  family
	Windows []windowQuota
}

type bucket struct {
	ID, Window, Name string
	Remaining        *float64
	Reset            time.Time
	Disabled         bool
}

// windowKind names a bucket's window from its text; "" when it names none.
func (b bucket) windowKind() string {
	t := strings.ToLower(b.Window + " " + b.ID + " " + b.Name)
	switch {
	case strings.Contains(t, "week") || strings.Contains(t, "7d"):
		return "weekly"
	case strings.Contains(t, "5h") || strings.Contains(t, "five hour") || strings.Contains(t, "5 hour"):
		return "5h"
	case strings.Contains(t, "daily") || strings.Contains(t, "24h") || strings.Contains(t, "day"):
		return "daily"
	}
	return ""
}

// quotaSummary reads the account-wide quota windows (the only quota a
// free-tier account has).
func (c *cloudClient) quotaSummary(ctx context.Context, token, project string) ([]quotaGroup, error) {
	body := map[string]string{}
	if project != "" {
		body["project"] = project
	}
	extra := map[string]string{"x-client-name": "antigravity", "x-client-version": c.version()}
	b, err := c.rpcFailover(ctx, c.quotaTimeout, "retrieveUserQuotaSummary", token, body, extra)
	if err != nil {
		return nil, err
	}
	type wireGroup struct {
		DisplayName string `json:"displayName"`
		Buckets     []struct {
			BucketID          string   `json:"bucketId"`
			Window            string   `json:"window"`
			DisplayName       string   `json:"displayName"`
			RemainingFraction *float64 `json:"remainingFraction"`
			ResetTime         any      `json:"resetTime"`
			Disabled          bool     `json:"disabled"`
		} `json:"buckets"`
	}
	var resp struct {
		Groups       []wireGroup `json:"groups"`
		QuotaSummary struct {
			Groups []wireGroup `json:"groups"`
		} `json:"quotaSummary"`
	}
	if json.Unmarshal(b, &resp) != nil {
		return nil, errors.New("cloud code: bad quota summary")
	}
	groups := resp.QuotaSummary.Groups
	if len(groups) == 0 {
		groups = resp.Groups
	}
	var out []quotaGroup
	idx := map[family]int{}
	for _, g := range groups {
		name := strings.ToLower(g.DisplayName)
		var fam family
		var prefix string
		switch {
		case strings.Contains(name, "gemini"):
			fam, prefix = familyGemini, "Gemini"
		case strings.Contains(name, "claude") || strings.Contains(name, "gpt"):
			fam, prefix = familyClaude, "Claude & GPT"
		default:
			continue
		}
		bs := make([]bucket, 0, len(g.Buckets))
		for _, w := range g.Buckets {
			bs = append(bs, bucket{ID: w.BucketID, Window: w.Window, Name: w.DisplayName,
				Remaining: w.RemainingFraction, Reset: parseTime(w.ResetTime), Disabled: w.Disabled})
		}
		kinds := make([]string, len(bs))
		unnamed, latest := 0, -1
		for i, w := range bs {
			kinds[i] = w.windowKind()
			if kinds[i] == "" {
				unnamed++
				if latest < 0 || w.Reset.After(bs[latest].Reset) {
					latest = i
				}
			}
		}
		for i := range bs {
			if kinds[i] == "" {
				kinds[i] = "daily"
				if unnamed > 1 && i == latest {
					kinds[i] = "weekly"
				}
			}
		}
		var windows []windowQuota
		for i, w := range bs {
			rem := fraction(w.Remaining, w.Reset)
			if w.Disabled {
				if kinds[i] == "weekly" {
					continue
				}
				rem = 0
			}
			windows = append(windows, windowQuota{Label: prefix + " · " + kinds[i], Remaining: rem, ResetAt: w.Reset})
		}
		if j, ok := idx[fam]; ok {
			out[j].Windows = append(out[j].Windows, windows...)
		} else {
			idx[fam] = len(out)
			out = append(out, quotaGroup{Family: fam, Windows: windows})
		}
	}
	return out, nil
}

// stream posts a generate request. A 429 or 5xx is retried once on the
// sandbox host; any non-2xx answer comes back as *upstreamError. The caller
// closes the response body.
func (c *cloudClient) stream(ctx context.Context, token string, body []byte, accept string) (*http.Response, error) {
	const path = "/v1internal:streamGenerateContent?alt=sse"
	resp, err := c.do(ctx, http.MethodPost, c.base+path, token, accept, body, nil)
	if err != nil && c.sandbox != "" && ctx.Err() == nil {
		var ue *upstreamError
		if errors.As(err, &ue) && shouldFailOver(err) {
			return c.do(ctx, http.MethodPost, c.sandbox+path, token, accept, body, nil)
		}
	}
	return resp, err
}
