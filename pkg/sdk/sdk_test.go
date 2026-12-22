package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "11.10.0" {
		t.Fatalf("APIVersion = %q, want 11.10.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"11.0.0", true},
		{"v11.0.0", true},
		{"11.1.0", true},
		{"11.2.0", true},
		{"11.3.0", true},
		{"11.4.0", true},
		{"11.5.0", true},
		{"11.6.0", true},
		{"11.7.0", true},
		{"11.8.0", true},
		{"11.9.0", true},
		{"11.10.0", true},
		{"11.11.0", false},
		{"10.0.0", false},
		{"12.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
