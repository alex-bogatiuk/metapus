package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "18.0.0" {
		t.Fatalf("APIVersion = %q, want 18.0.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"18.0.0", true},
		{"v18.0.0", true},
		{"18.0.1", true},
		{"18.1.0", false},
		{"13.0.0", false},
		{"15.0.0", false},
		{"17.0.0", false},
		{"19.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
