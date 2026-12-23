package appstreams

import (
	"encoding/json"
	"testing"
)

func TestPersonnelVerifiedValues(t *testing.T) {
	const assignment = `{"membership_id":"b4df2406-cdc5-4f62-8ee5-aa2bf0ae3d1b","from":"2026-01-01T12:00:00.123456Z"`
	cases := []struct {
		field   string
		valid   []string
		invalid []string
	}{
		{"staff_number", []string{`"00A-01"`}, []string{`1`, `""`, `"a b"`}},
		{"personnel_type", []string{`"职员"`}, []string{`false`, `"  "`}},
		{"employment_start", []string{`"2024-02-29"`}, []string{`"2026-02-29"`, `"2026-1-01"`, `"2026-01-01T00:00:00Z"`}},
		{"employment_until", []string{`"2026-01-01"`}, []string{`""`, `"2026-00-01"`}},
		{"employment_status", []string{`"employed"`, `"separated"`}, []string{`"active"`, `true`}},
		{"position", []string{`[` + assignment + `,"code":"001","name":"Position"}]`, `[` + assignment + `,"state":"none"}]`},
			[]string{`[]`, `[null]`, `[` + assignment + `,"code":"001"}]`, `[` + assignment + `,"state":"none","name":"private"}]`,
				`[` + assignment + `,"state":"none","until":null}]`, `[` + assignment + `,"state":"none","until":"2025-01-01T00:00:00Z"}]`,
				`[{"membership_id":"invalid","from":"2026-01-01T00:00:00Z","state":"none"}]`}},
		{"probation_period", []string{`{"kind":"fixed","from":"2026-01-01","until":"2026-02-01"}`},
			[]string{`{"kind":"fixed","from":"2026-01-01","until":"2026-01-01"}`, `{"kind":"indefinite","from":"2026-01-01","until":""}`, `{"kind":"fixed","from":"2026-01-01","until":"2026-02-01","effective_until":"2026-02-01"}`}},
		{"contract_period", []string{`{"kind":"fixed","from":"2026-01-01","until":"2026-05-01","effective_until":"2026-04-01"}`,
			`{"kind":"indefinite","from":"2026-01-01","until":"","effective_until":""}`, `{"kind":"indefinite","from":"2026-01-01","until":"","effective_until":"2026-10-01"}`},
			[]string{`{"kind":"fixed","from":"2026-01-01","until":"2026-02-01","effective_until":"2026-03-01"}`, `{"kind":"fixed","from":"2026-01-01","until":"2026-02-01","effective_until":""}`,
				`{"kind":"indefinite","from":"2026-01-01","until":null,"effective_until":""}`, `{"kind":"indefinite","from":"2026-01-01","until":"","effective_until":null}`, `{"kind":"indefinite","from":"2026-01-01","until":""}`}},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			check := func(value string) bool {
				return validFields(map[string]json.RawMessage{tc.field: json.RawMessage(`{"state":"verified","value":` + value + `}`)}, []string{tc.field})
			}
			for _, value := range tc.valid {
				if !check(value) {
					t.Errorf("rejected %s", value)
				}
			}
			for _, value := range append(tc.invalid, `{}`, `null`) {
				if check(value) {
					t.Errorf("accepted %s", value)
				}
			}
		})
	}
}

func TestPersonnelFieldStates(t *testing.T) {
	for _, tc := range []struct {
		field string
		raw   string
		valid bool
	}{
		{"employment_start", `{"state":"unknown","value":null}`, true},
		{"staff_number", `{"state":"unverified","value":null}`, true},
		{"employment_until", `{"state":"open","value":null}`, true},
		{"probation_period", `{"state":"none","value":null}`, true},
		{"position", `{"state":"none","value":null}`, true},
		{"employment_start", `{"state":"open","value":null}`, false},
		{"staff_number", `{"state":"none","value":null}`, false},
		{"personnel_type", `{"state":"unknown","value":"staff"}`, false},
		{"position", `{"state":"none"}`, false},
		{"position", `{"state":"none","value":null,"extra":"private"}`, false},
		{"employment_until", `{"state":"open","value":"2026-01-01","value":null}`, false},
		{"unknown_field", `{"state":"unknown","value":null}`, false},
	} {
		fields := map[string]json.RawMessage{tc.field: json.RawMessage(tc.raw)}
		if got := validFields(fields, []string{tc.field}); got != tc.valid {
			t.Errorf("%s %s valid=%t, want %t", tc.field, tc.raw, got, tc.valid)
		}
	}
}
