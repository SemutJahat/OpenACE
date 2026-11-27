// Package apifault says whether a provider's error answer is about the
// account (its key or its limits) rather than about the request, so the
// server can try the call with another account.
package apifault

import (
	"encoding/json"
	"strings"
)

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
// Gemini's own 429 message ("You exceeded your current quota") is the same
// for every limit, so it is not one of them: the limit is in the quota id.
var quotaWords = []string{"perday", "per day", "per_day", "insufficient_quota"}

// QuotaIDs returns the quota ids a Google API error names in its
// QuotaFailure violations (such as GenerateRequestsPerDayPerProjectPerModel),
// space separated, or "" when it names none. Pass them to Classify with the
// message: they tell a per-day limit from a per-minute one.
func QuotaIDs(body []byte) string {
	var v struct {
		Error struct {
			Details []struct {
				Violations []struct {
					QuotaID string `json:"quotaId"`
				} `json:"violations"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	var ids []string
	for _, d := range v.Error.Details {
		for _, x := range d.Violations {
			if x.QuotaID != "" {
				ids = append(ids, x.QuotaID)
			}
		}
	}
	return strings.Join(ids, " ")
}

// Classify maps a provider's answer: its HTTP status, its error reason (a
// status or detail reason such as API_KEY_INVALID) and its message (with
// any QuotaIDs appended).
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
