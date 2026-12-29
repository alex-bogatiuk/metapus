package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "21.0.0" {
		t.Fatalf("APIVersion = %q, want 21.0.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"21.0.0", true},
		{"v21.0.0", true},
		{"21.0.1", true},
		{"21.1.0", false},
		{"20.18.0", false},
		{"13.0.0", false},
		{"15.0.0", false},
		{"18.0.0", false},
		{"19.5.0", false},
		{"22.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
