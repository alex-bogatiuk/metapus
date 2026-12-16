package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "7.0.0" {
		t.Fatalf("APIVersion = %q, want 7.0.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"7.0.0", true},
		{"v7.0.3", true},
		{"7.1.0", false},
		{"6.2.0", false},
		{"8.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
