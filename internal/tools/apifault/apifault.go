// Package apifault says whether a provider's error answer is about the
// account (its key or its limits) rather than about the request, so the
// server can try the call with another account.
package apifault

import "strings"

// Kind is what an error says about the account that made the call.
type Kind string

const (
	// None: not about the account (a bad request, a server error).
	None Kind = ""
	// Rate: the account sent too many requests for now.
	Rate Kind = "rate"
	// Quota: the account used up a daily or billing quota.
	Quota Kind = "quota"
	// Refused: the provider refused the key.
	Refused Kind = "refused"
)

// Faulter is an error that knows what it says about the account.
type Faulter interface {
	AccountFault() Kind
}

// quotaWords mark a daily or billing quota, as opposed to a per-minute limit.
var quotaWords = []string{"perday", "per day", "per_day", "insufficient_quota", "exceeded your current quota"}

// Classify maps a provider's answer: its HTTP status, its error reason (a
// status or detail reason such as API_KEY_INVALID) and its message.
func Classify(status int, reason, message string) Kind {
	text := strings.ToLower(reason + " " + message)
	if reason == "API_KEY_INVALID" || (status == 400 && strings.Contains(text, "api key not valid")) {
		return Refused
	}
	if status == 429 || status == 403 {
		for _, w := range quotaWords {
			if strings.Contains(text, w) {
				return Quota
			}
		}
	}
	switch status {
	case 429:
		return Rate
	case 401, 403:
		return Refused
	}
	return None
}
