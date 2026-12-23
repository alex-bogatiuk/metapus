package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "15.0.0" {
		t.Fatalf("APIVersion = %q, want 15.0.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"15.0.0", true},
		{"v15.0.0", true},
		{"15.0.1", true},
		{"15.1.0", false},
		{"13.0.0", false},
		{"14.0.0", false},
		{"16.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
