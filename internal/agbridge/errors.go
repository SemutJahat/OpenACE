package agbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// errNetwork marks a refused, reset or otherwise failed connection.
var errNetwork = errors.New("cloud code: connection failed")

// maxCooldown caps every stated reset.
const maxCooldown = 24 * time.Hour

// upstreamError is a Google error answer (HTTP body or in-stream frame).
// Error() never carries the body text.
type upstreamError struct {
	Status        int
	Code          string // error.status, e.g. RESOURCE_EXHAUSTED
	Reason        string // ErrorInfo reason, e.g. QUOTA_EXHAUSTED
	Message       string
	ValidationURL string
	Model         string
	Reset         time.Duration // largest delay stated in the body
	Header        http.Header   // response headers, for retry-after parsing
}

func (e *upstreamError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("cloud code: %d", e.Status)
	}
	return fmt.Sprintf("cloud code: %d %s", e.Status, e.Code)
}

var (
	proseDelay = regexp.MustCompile(`(?i)(?:resets? in|reset after|try again in)\s+((?:\d+(?:\.\d+)?\s*(?:ms|h|m|s)\s*)+)`)
	proseStamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z`)
)

// parseDelay reads a Go duration ("165h46m45.01s") or plain seconds ("45s", "45").
func parseDelay(s string) (time.Duration, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return 0, false
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return d, true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 0 {
		return time.Duration(f * float64(time.Second)), true
	}
	return 0, false
}

// parseUpstreamError builds an upstreamError from a Google error body. A body
// that is not Google's error shape still yields an error with the status.
func parseUpstreamError(status int, hdr http.Header, body []byte) *upstreamError {
	e := &upstreamError{Status: status, Header: hdr}
	var env struct {
		Error struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
			Details []struct {
				Reason     string            `json:"reason"`
				Metadata   map[string]string `json:"metadata"`
				RetryDelay string            `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &env) != nil {
		return e
	}
	er := env.Error
	e.Message = er.Message
	e.Code = er.Status
	if f, ok := er.Code.(float64); ok && e.Status == 0 {
		e.Status = int(f)
	}
	var best time.Duration
	note := func(d time.Duration) {
		if d > best {
			best = d
		}
	}
	for _, d := range er.Details {
		if d.Reason != "" && e.Reason == "" {
			e.Reason = d.Reason
		}
		if v := d.Metadata["validation_url"]; v != "" && e.ValidationURL == "" {
			e.ValidationURL = v
		}
		if v := d.Metadata["model"]; v != "" && e.Model == "" {
			e.Model = v
		}
		if x, ok := parseDelay(d.Metadata["quotaResetDelay"]); ok {
			note(x)
		}
		if t, err := time.Parse(time.RFC3339, d.Metadata["quotaResetTimeStamp"]); err == nil {
			note(time.Until(t))
		}
		if x, ok := parseDelay(d.RetryDelay); ok {
			note(x)
		}
	}
	if m := proseDelay.FindStringSubmatch(er.Message); m != nil {
		if x, ok := parseDelay(m[1]); ok {
			note(x)
		}
	}
	if s := proseStamp.FindString(er.Message); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			note(time.Until(t))
		}
	}
	e.Reset = best
	return e
}

// headerDelay is the largest delay the retry-after style headers state.
func headerDelay(h http.Header) time.Duration {
	var best time.Duration
	note := func(d time.Duration) {
		if d > best {
			best = d
		}
	}
	ms := func(name string) {
		if f, err := strconv.ParseFloat(strings.TrimSpace(h.Get(name)), 64); err == nil && f > 0 {
			note(time.Duration(f * float64(time.Millisecond)))
		}
	}
	secs := func(name string) {
		v := strings.TrimSpace(h.Get(name))
		if v == "" {
			return
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			if f > 1e9 { // epoch seconds
				note(time.Until(time.Unix(int64(f), 0)))
			} else {
				note(time.Duration(f * float64(time.Second)))
			}
			return
		}
		if t, err := http.ParseTime(v); err == nil {
			note(time.Until(t))
		}
	}
	ms("retry-after-ms")
	ms("x-ratelimit-reset-ms")
	secs("retry-after")
	secs("x-ratelimit-reset")
	secs("x-ratelimit-reset-requests")
	return best
}

// errClass is what a failed attempt means for the account and the request.
type errClass int

const (
	classQuota errClass = iota
	classRateLimit
	classBareLimit
	classCapacity
	classTransient
	classLicense
	classAuth
	classVerify
	classInvalid
	classContextLength
	classOther
)

func hasAny(text string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// classify maps an attempt's error to a class and the cooldown it states.
func classify(err error) (errClass, time.Duration) {
	var ue *upstreamError
	if !errors.As(err, &ue) {
		var ne net.Error
		if errors.Is(err, errNetwork) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) ||
			(errors.As(err, &ne) && ne.Timeout()) {
			return classTransient, 0
		}
		return classOther, 0
	}
	text := strings.ToLower(ue.Reason + " " + ue.Code + " " + ue.Message)
	delay := min(max(ue.Reset, headerDelay(ue.Header)), maxCooldown)

	switch {
	case hasAny(text, "valid license"):
		return classLicense, 0
	case ue.Reason == "VALIDATION_REQUIRED" || ue.ValidationURL != "":
		return classVerify, 0
	case ue.Status == http.StatusUnauthorized:
		return classAuth, 0
	case ue.Status == http.StatusForbidden && ue.Code == "UNAUTHENTICATED" &&
		!hasAny(text, "quota", "policy"):
		return classAuth, 0
	case hasAny(text, "capacity", "overloaded", "temporarily unavailable") ||
		ue.Status == http.StatusServiceUnavailable || ue.Status == 529:
		return classCapacity, delay
	}
	quotaWords := hasAny(text, "quota_exhausted", "insufficient_quota", "quota_exceeded",
		"exceeded your current quota", "individual quota", "quota exhausted") &&
		!hasAny(text, "per minute", "perminute")
	switch {
	case ue.Status == http.StatusTooManyRequests:
		if delay < 30*time.Second {
			return classBareLimit, 0
		}
		if ue.Reason == "QUOTA_EXHAUSTED" {
			return classQuota, delay
		}
		if quotaWords {
			return classQuota, delay
		}
		return classRateLimit, delay
	case ue.Status == http.StatusPaymentRequired || (ue.Status == http.StatusForbidden && quotaWords):
		return classQuota, delay
	case ue.Status >= 500:
		return classTransient, 0
	case ue.Status == http.StatusBadRequest:
		if hasAny(text, "token count", "context length", "context window", "too many tokens", "input token") {
			return classContextLength, 0
		}
		return classInvalid, 0
	}
	return classOther, 0
}
