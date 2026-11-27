package apifault

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		status          int
		reason, message string
		want            Kind
	}{
		{400, "API_KEY_INVALID", "", Refused},
		{400, "", "API key not valid. Please pass a valid API key.", Refused},
		{400, "", "Invalid prompt", None},
		{429, "RESOURCE_EXHAUSTED", "Quota exceeded for metric: generate_requests_per_model_per_day", Quota},
		{429, "", "quota GenerateRequestsPerDayPerProjectPerModel exceeded", Quota},
		{403, "", "Quota exceeded: requests per day", Quota},
		{429, "insufficient_quota", "", Quota},
		{429, "", "You exceeded your current quota, please check your plan", Rate},
		{429, "RESOURCE_EXHAUSTED", "Resource has been exhausted (e.g. check quota).", Rate},
		{429, "", "", Rate},
		{401, "", "", Refused},
		{403, "PERMISSION_DENIED", "denied", Refused},
		{404, "", "not found", None},
		{500, "", "internal", None},
		{503, "", "overloaded", None},
	}
	for _, c := range cases {
		if got := Classify(c.status, c.reason, c.message); got != c.want {
			t.Errorf("Classify(%d, %q, %q) = %q, want %q", c.status, c.reason, c.message, got, c.want)
		}
	}
}

// geminiQuotaBody is a Gemini 429 as it really comes: the same message for
// every limit, with the limit named only in the QuotaFailure violation.
func geminiQuotaBody(quotaID string) string {
	return `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details. For more information on this error, head to: https://ai.google.dev/gemini-api/docs/rate-limits.","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaMetric":"generativelanguage.googleapis.com/generate_content_free_tier_requests","quotaId":"` + quotaID + `","quotaValue":"15"}]},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"26s"}]}}`
}

func TestQuotaIDs(t *testing.T) {
	if got := QuotaIDs([]byte(geminiQuotaBody("GenerateRequestsPerDayPerProjectPerModel-FreeTier"))); got != "GenerateRequestsPerDayPerProjectPerModel-FreeTier" {
		t.Errorf("per day: %q", got)
	}
	if got := QuotaIDs([]byte(`{"error":{"details":[{"violations":[{"quotaId":"A"},{"quotaId":"B"}]}]}}`)); got != "A B" {
		t.Errorf("two: %q", got)
	}
	for _, b := range []string{`not json`, `{}`, `{"error":{"message":"x"}}`} {
		if got := QuotaIDs([]byte(b)); got != "" {
			t.Errorf("%s: %q", b, got)
		}
	}
}
