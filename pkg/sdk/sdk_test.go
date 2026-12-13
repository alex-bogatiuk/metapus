package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "5.10.0" {
		t.Fatalf("APIVersion = %q, want 5.10.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"5.0.0", true},
		{"5.1.0", true},
		{"v5.1.7", true},
		{"4.2.0", false},
		{"5.2.0", true},
		{"5.3.0", true},
		{"5.4.0", true},
		{"5.5.0", true},
		{"5.6.0", true},
		{"5.7.0", true},
		{"5.8.0", true},
		{"5.9.0", true},
		{"5.10.0", true},
		{"5.11.0", false},
		{"6.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
