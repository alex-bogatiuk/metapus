package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "9.0.0" {
		t.Fatalf("APIVersion = %q, want 9.0.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"9.0.0", true},
		{"v9.0.0", true},
		{"9.1.0", false},
		{"8.2.0", false},
		{"10.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
