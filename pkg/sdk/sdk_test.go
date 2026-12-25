package sdk

import "testing"

func TestCompatible(t *testing.T) {
	t.Parallel()
	if APIVersion != "17.1.0" {
		t.Fatalf("APIVersion = %q, want 17.1.0", APIVersion)
	}
	tests := []struct {
		give string
		want bool
	}{
		{"17.0.0", true},
		{"v17.0.0", true},
		{"17.0.1", true},
		{"17.1.0", true},
		{"17.1.1", true},
		{"17.2.0", false},
		{"13.0.0", false},
		{"15.0.0", false},
		{"16.1.0", false},
		{"18.0.0", false},
		{"5.0", false},
		{"five", false},
	}
	for _, tt := range tests {
		if err := Compatible(tt.give); (err == nil) != tt.want {
			t.Errorf("Compatible(%q) = %v, want ok=%v", tt.give, err, tt.want)
		}
	}
}
