package agbridge

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionIdle = 30 * time.Minute
	sessionMax  = 256
)

// sessionState is what Cloud Code expects to stay the same, or to count up,
// across the turns of one conversation on one wire model (notes §4).
type sessionState struct {
	agentID, trajectoryID, sessionID string
	step                             int
	lastResponseID                   string
	used                             time.Time
}

type sessionKey struct{ conv, wire string }

// sessionStore keeps session states for 30 minutes idle, at most 256.
type sessionStore struct {
	mu sync.Mutex
	m  map[sessionKey]*sessionState
}

// begin counts one request of (conv, wire) and returns a copy of its state.
// A new state starts at step 2. Using another model in a conversation drops
// the states of its other models.
func (s *sessionStore) begin(conv, wire, seed string, now time.Time) sessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[sessionKey]*sessionState{}
	}
	for k, st := range s.m {
		if now.Sub(st.used) > sessionIdle || (k.conv == conv && k.wire != wire) {
			delete(s.m, k)
		}
	}
	k := sessionKey{conv, wire}
	st := s.m[k]
	if st == nil {
		for len(s.m) >= sessionMax {
			var oldest sessionKey
			var at time.Time
			for k2, st2 := range s.m {
				if at.IsZero() || st2.used.Before(at) {
					oldest, at = k2, st2.used
				}
			}
			delete(s.m, oldest)
		}
		st = &sessionState{agentID: newUUID(), trajectoryID: newUUID(), sessionID: sessionIDFor(seed), step: 1}
		s.m[k] = st
	}
	st.step++
	st.used = now
	return *st
}

// setLastResponse records the responseId Google gave, for the next turn's
// last_execution_id.
func (s *sessionStore) setLastResponse(conv, wire, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.m[sessionKey{conv, wire}]; st != nil {
		st.lastResponseID = id
	}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var integerRe = regexp.MustCompile(`^-?[0-9]+$`)

// sessionIDFor builds the negative decimal sessionId from the first user
// text (notes §4): an integer seed is used as is; otherwise the first 8 hex
// characters of its sha256, masked to 63 bits and OR-ed with a random value
// below 9e18.
func sessionIDFor(seed string) string {
	if integerRe.MatchString(seed) {
		return "-" + strings.TrimPrefix(seed, "-")
	}
	sum := sha256.Sum256([]byte(seed))
	h, _ := strconv.ParseUint(hex.EncodeToString(sum[:4]), 16, 64)
	var rb [8]byte
	_, _ = rand.Read(rb[:])
	n := (h & 0x7FFFFFFFFFFFFFFF) | (binary.BigEndian.Uint64(rb[:]) % 9e18)
	return "-" + strconv.FormatUint(n, 10)
}

type envelopeRequest struct {
	geminiRequest
	GenerationConfig map[string]any    `json:"generationConfig,omitempty"`
	Labels           map[string]string `json:"labels"`
	SessionID        string            `json:"sessionId"`
}

type envelope struct {
	RequestID   string          `json:"requestId"`
	Model       string          `json:"model"`
	UserAgent   string          `json:"userAgent"`
	RequestType string          `json:"requestType"`
	Project     string          `json:"project,omitempty"`
	Request     envelopeRequest `json:"request"`
}

// buildEnvelope wraps the Gemini payload in the Cloud Code agent envelope
// (notes §4, §9) for the logical model, the account's project and the
// conversation's session state.
func buildEnvelope(gr geminiRequest, logical, project string, st *sessionState) []byte {
	wire := wireModel(logical)
	claude := strconv.FormatBool(strings.Contains(logical, "claude"))
	labels := map[string]string{
		"trajectory_id":            st.trajectoryID,
		"last_step_index":          strconv.Itoa(st.step - 1),
		"used_claude":              claude,
		"used_claude_conservative": claude,
	}
	if st.lastResponseID != "" {
		labels["last_execution_id"] = st.lastResponseID
	}
	if e := modelEnum(wire); e != "" {
		labels["model_enum"] = e
	}
	gen := map[string]any{}
	if c := outputCap(wire); c > 0 {
		gen["maxOutputTokens"] = c
	}
	if tb := thinkingBudget(logical); tb > 0 {
		gen["thinkingConfig"] = map[string]any{"includeThoughts": true, "thinkingBudget": tb}
	}
	env := envelope{
		RequestID:   fmt.Sprintf("agent/%s/%d/%s/%d", st.agentID, time.Now().UnixMilli(), st.trajectoryID, st.step),
		Model:       wire,
		UserAgent:   "antigravity",
		RequestType: "agent",
		Project:     project,
		Request:     envelopeRequest{geminiRequest: gr, GenerationConfig: gen, Labels: labels, SessionID: st.sessionID},
	}
	b, _ := json.Marshal(env)
	return b
}
