package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "12.3.0" {
		t.Fatalf("APIVersion = %q, want 12.3.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"12.0.0", true},
		{"v12.0.0", true},
		{"12.0.1", true},
		{"12.1.0", true},
		{"12.2.0", true},
		{"12.3.0", true},
		{"12.4.0", false},
		{"11.0.0", false},
		{"11.10.0", false},
		{"13.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
