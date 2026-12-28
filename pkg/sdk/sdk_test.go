package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "20.18.0" {
		t.Fatalf("APIVersion = %q, want 20.18.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"20.0.0", true},
		{"v20.0.0", true},
		{"20.0.1", true},
		{"20.1.0", true},
		{"20.2.0", true},
		{"20.3.0", true},
		{"20.4.0", true},
		{"20.5.0", true},
		{"20.6.0", true},
		{"20.7.0", true},
		{"20.8.0", true},
		{"20.9.0", true},
		{"20.10.0", true},
		{"20.11.0", true},
		{"20.12.0", true},
		{"20.13.0", true},
		{"20.14.0", true},
		{"20.15.0", true},
		{"20.16.0", true},
		{"20.17.0", true},
		{"20.18.0", true},
		{"20.19.0", false},
		{"13.0.0", false},
		{"15.0.0", false},
		{"18.0.0", false},
		{"19.5.0", false},
		{"21.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
