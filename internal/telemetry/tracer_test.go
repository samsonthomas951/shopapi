package telemetry

import "testing"

// TestEnvFloat covers the helper that drives sampler ratio. Production
// flips the sampler from "always" to "ratio" via this single env var,
// so a typo / parse failure must fall back to the explicit default
// rather than silently dropping all traces.
func TestEnvFloat(t *testing.T) {
	cases := []struct {
		name string
		set  string // empty → unset
		def  float64
		want float64
	}{
		{"unset returns default", "", 1.0, 1.0},
		{"valid zero", "0.0", 1.0, 0.0},
		{"valid fraction", "0.05", 1.0, 0.05},
		{"malformed falls back", "not-a-number", 0.5, 0.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set == "" {
				t.Setenv("OTEL_TRACES_SAMPLER_ARG", "")
			} else {
				t.Setenv("OTEL_TRACES_SAMPLER_ARG", tc.set)
			}
			got := envFloat("OTEL_TRACES_SAMPLER_ARG", tc.def)
			if got != tc.want {
				t.Fatalf("envFloat(%q, %v) = %v, want %v", tc.set, tc.def, got, tc.want)
			}
		})
	}
}
