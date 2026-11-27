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
		{429, "", "You exceeded your current quota, please check your plan", Quota},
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
