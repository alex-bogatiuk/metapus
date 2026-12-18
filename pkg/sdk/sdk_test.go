package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "10.0.0" {
		t.Fatalf("APIVersion = %q, want 10.0.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"10.0.0", true},
		{"v10.0.0", true},
		{"10.1.0", false},
		{"9.0.0", false},
		{"11.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
