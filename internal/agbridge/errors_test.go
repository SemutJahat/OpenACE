package agbridge

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const quotaBody = `{"error":{"code":429,"message":"Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 165h46m45s.","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"QUOTA_EXHAUSTED","domain":"cloudcode-pa.googleapis.com","metadata":{"uiMessage":"true","model":"claude-sonnet-4-6","quotaResetDelay":"165h46m45.017558959s","quotaResetTimeStamp":"2026-11-15T12:12:39Z"}},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"596805.017558959s"}]}}`

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		hdr    http.Header
		want   errClass
		reset  time.Duration
	}{
		{"quota capped", 429, quotaBody, nil, classQuota, 24 * time.Hour},
		{"quota exhausted without delay", 429, `{"error":{"code":429,"message":"Individual quota reached.","status":"RESOURCE_EXHAUSTED","details":[{"reason":"QUOTA_EXHAUSTED"}]}}`, nil, classBareLimit, 0},
		{"prose milliseconds", 429, `{"error":{"code":429,"message":"Too many requests, try again in 500ms","status":"RESOURCE_EXHAUSTED"}}`, nil, classBareLimit, 0},
		{"bare resource exhausted", 429, `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`, nil, classBareLimit, 0},
		{"rate limit with retryDelay", 429, `{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"45s"}]}}`, nil, classRateLimit, 45 * time.Second},
		{"rate limit under 30s is bare", 429, `{"error":{"code":429,"message":"slow","status":"RESOURCE_EXHAUSTED","details":[{"retryDelay":"10s"}]}}`, nil, classBareLimit, 0},
		{"header delay", 429, `{"error":{"code":429,"message":"slow","status":"RESOURCE_EXHAUSTED"}}`, http.Header{"Retry-After": {"90"}}, classRateLimit, 90 * time.Second},
		{"prose delay", 429, `{"error":{"code":429,"message":"Too many requests, try again in 2m30s","status":"RESOURCE_EXHAUSTED"}}`, nil, classRateLimit, 150 * time.Second},
		{"verify", 403, `{"error":{"code":403,"message":"Verify your account to continue.","status":"PERMISSION_DENIED","details":[{"reason":"VALIDATION_REQUIRED","domain":"cloudcode-pa.googleapis.com","metadata":{"validation_url":"https://accounts.google.com/verify"}}]}}`, nil, classVerify, 0},
		{"license", 403, `{"error":{"code":403,"message":"You do not have a valid license of this product.","status":"PERMISSION_DENIED"}}`, nil, classLicense, 0},
		{"unauthenticated 403", 403, `{"error":{"code":403,"message":"Request had invalid credentials.","status":"UNAUTHENTICATED"}}`, nil, classAuth, 0},
		{"401", 401, `{"error":{"code":401,"message":"bad token","status":"UNAUTHENTICATED"}}`, nil, classAuth, 0},
		{"503", 503, `{"error":{"code":503,"message":"unavailable","status":"UNAVAILABLE"}}`, nil, classCapacity, 0},
		{"capacity wording", 429, `{"error":{"code":429,"message":"Model is overloaded","status":"RESOURCE_EXHAUSTED"}}`, nil, classCapacity, 0},
		{"500", 500, `{"error":{"code":500,"message":"oops","status":"INTERNAL"}}`, nil, classTransient, 0},
		{"context length", 400, `{"error":{"code":400,"message":"The input token count exceeds the maximum","status":"INVALID_ARGUMENT"}}`, nil, classContextLength, 0},
		{"invalid", 400, `{"error":{"code":400,"message":"Request contains an invalid argument.","status":"INVALID_ARGUMENT"}}`, nil, classInvalid, 0},
		{"not json", 502, `<html>bad gateway</html>`, nil, classTransient, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ue := parseUpstreamError(c.status, c.hdr, []byte(c.body))
			got, reset := classify(ue)
			if got != c.want {
				t.Fatalf("class = %d, want %d", got, c.want)
			}
			// Stated resets are measured from now, so allow slack.
			if d := reset - c.reset; d > time.Second || d < -time.Second {
				t.Errorf("reset = %v, want %v", reset, c.reset)
			}
		})
	}
}

func TestClassifyVerifyKeepsURL(t *testing.T) {
	ue := parseUpstreamError(403, nil, []byte(`{"error":{"code":403,"status":"PERMISSION_DENIED","details":[{"reason":"VALIDATION_REQUIRED","metadata":{"validation_url":"https://v.example/x"}}]}}`))
	if ue.ValidationURL != "https://v.example/x" {
		t.Errorf("ValidationURL = %q", ue.ValidationURL)
	}
}

func TestClassifyNonUpstream(t *testing.T) {
	if c, _ := classify(context.DeadlineExceeded); c != classTransient {
		t.Errorf("deadline = %d", c)
	}
	if c, _ := classify(errors.New("boom")); c != classOther {
		t.Errorf("other = %d", c)
	}
}

func TestUpstreamErrorTextHasNoBody(t *testing.T) {
	ue := parseUpstreamError(429, nil, []byte(`{"error":{"code":429,"message":"secret-token-xyz","status":"RESOURCE_EXHAUSTED"}}`))
	if strings.Contains(ue.Error(), "secret-token-xyz") {
		t.Errorf("Error() leaks the body: %q", ue.Error())
	}
	if ue.Error() != "cloud code: 429 RESOURCE_EXHAUSTED" {
		t.Errorf("Error() = %q", ue.Error())
	}
}
