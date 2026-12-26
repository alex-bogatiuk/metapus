package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "19.2.0" {
		t.Fatalf("APIVersion = %q, want 19.2.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"19.2.0", true},
		{"v19.2.0", true},
		{"19.0.1", true},
		{"19.3.0", false},
		{"13.0.0", false},
		{"15.0.0", false},
		{"18.0.0", false},
		{"20.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
