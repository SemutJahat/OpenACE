package tts

import (
	"unicode/utf8"

	"openace/internal/tools/apifault"
)

// maxResponse bounds what is read from a provider (minutes of base64
// audio are a few tens of MB).
const maxResponse = 64 << 20

// APIError is a speech provider answering with a non-2xx status. Its
// message never contains the key.
type APIError struct {
	Status int
	Reason string
	msg    string
	detail string // the provider's message, without the key
	quota  string // the quota ids the answer names, for AccountFault only
}

func (e *APIError) Error() string { return e.msg }

// AccountFault says whether the answer is about the account (its key or
// its limits).
func (e *APIError) AccountFault() apifault.Kind {
	return apifault.Classify(e.Status, e.Reason, e.detail+" "+e.quota)
}

// Word is one whitespace-separated word with its timing, in seconds.
type Word struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// truncate cuts s to at most n runes.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
