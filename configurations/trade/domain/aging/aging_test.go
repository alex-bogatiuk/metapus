package aging

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseIntervals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		give    string
		want    []int
		wantErr bool
	}{
		{name: "default", give: DefaultIntervals, want: []int{7, 30, 60, 90}},
		{name: "semicolons and spaces", give: " 14 ; 45; 90 ", want: []int{14, 45, 90}},
		{name: "single boundary", give: "30", want: []int{30}},
		{name: "twelve boundaries", give: "1,2,3,4,5,6,7,8,9,10,11,12", want: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}},
		{name: "empty", give: "   ", wantErr: true},
		{name: "non numeric", give: "7, abc, 30", wantErr: true},
		{name: "zero value", give: "0, 30", wantErr: true},
		{name: "negative value", give: "-5, 30", wantErr: true},
		{name: "not increasing", give: "30, 10", wantErr: true},
		{name: "duplicate", give: "7, 30, 30", wantErr: true},
		{name: "too large", give: "7, 4000", wantErr: true},
		{name: "too many", give: "1,2,3,4,5,6,7,8,9,10,11,12,13", wantErr: true},
		{name: "empty element", give: "7, , 30", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseIntervals(tt.give)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()
	bounds := []int{7, 30, 60, 90}

	tests := []struct {
		name     string
		days     int
		byDoc    bool
		bounds   []int
		want     string
	}{
		{name: "not overdue", days: 0, byDoc: false, bounds: bounds, want: "1. В срок"},
		{name: "future due date", days: -5, byDoc: false, bounds: bounds, want: "1. В срок"},
		{name: "first overdue day", days: 1, byDoc: false, bounds: bounds, want: "2. 1–7 дн."},
		{name: "upper edge of first bucket", days: 7, byDoc: false, bounds: bounds, want: "2. 1–7 дн."},
		{name: "second overdue bucket", days: 8, byDoc: false, bounds: bounds, want: "3. 8–30 дн."},
		{name: "third overdue bucket", days: 45, byDoc: false, bounds: bounds, want: "4. 31–60 дн."},
		{name: "fourth overdue bucket", days: 90, byDoc: false, bounds: bounds, want: "5. 61–90 дн."},
		{name: "beyond last bucket", days: 91, byDoc: false, bounds: bounds, want: "6. Более 90 дн."},
		{name: "by document date day zero", days: 0, byDoc: true, bounds: bounds, want: "1. 0–7 дн."},
		{name: "by document date day 7", days: 7, byDoc: true, bounds: bounds, want: "1. 0–7 дн."},
		{name: "by document date day 8", days: 8, byDoc: true, bounds: bounds, want: "2. 8–30 дн."},
		{name: "by document date beyond", days: 120, byDoc: true, bounds: bounds, want: "5. Более 90 дн."},
		{name: "single day span", days: 1, byDoc: false, bounds: []int{1, 5}, want: "2. 1 дн."},
		{name: "two digit padding when >= 10 buckets", days: 100, byDoc: false, bounds: []int{5, 10, 15, 20, 30, 45, 60, 90}, want: "10. Более 90 дн."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, Classify(tt.days, tt.bounds, tt.byDoc))
		})
	}
}

func TestAgingSettingsValidateNormalizes(t *testing.T) {
	t.Parallel()
	s := AgingSettings{Intervals: "10;20, 45"}
	require.NoError(t, s.Validate(context.Background()))
	require.Equal(t, "10, 20, 45", s.Intervals)

	bad := AgingSettings{Intervals: "30, 10"}
	require.Error(t, bad.Validate(context.Background()))
}
