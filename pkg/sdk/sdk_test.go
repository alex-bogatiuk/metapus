package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "4.2.0" {
		t.Fatalf("APIVersion = %q, want 4.2.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"4.0.0", true},
		{"v4.0.7", true},
		{"3.14.0", false},
		{"4.1.0", true},
		{"4.1.7", true},
		{"4.2.0", true},
		{"4.2.7", true},
		{"4.3.0", false},
		{"5.0.0", false},
		{"4.0", false},
		{"three", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
