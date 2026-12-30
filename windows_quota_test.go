package main

import "testing"

func TestIndependentWindows(t *testing.T) {
	const at = 1798560359404
	ag := agSummary([]byte(`{"response":{"groups":[{"displayName":"Gemini","buckets":[{"window":"weekly","remainingFraction":1},{"window":"5h","remainingFraction":1},{"window":"unknown","remainingFraction":0}]}]}}`), at)
	if len(ag) != 2 || ag[0].Minutes != 10080 || ag[1].Minutes != 300 || ag[0].Label == ag[1].Label {
		t.Fatal(ag)
	}
	cc := claudeUsageRows([]byte(`{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":0.25},"seven_day":{"utilization":0.5}}}}`), at)
	if len(cc) != 2 || cc[0].Used != 25 || cc[1].Used != 50 {
		t.Fatal(cc)
	}
	cc = claudeUsageRows([]byte(`{"type":"control_response","response":{"request_id":"usage","subtype":"success","response":{"rate_limits":{"five_hour":{"used_percentage":0},"seven_day":{"utilization":52}}}}}`), at)
	if len(cc) != 2 || cc[1].Used != 52 {
		t.Fatal(cc)
	}
}
