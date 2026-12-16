package v1alpha1

import (
	"testing"
	"time"
)

func pcWith(versions ...ArgoCDVersion) *ProviderConfig {
	return &ProviderConfig{Spec: ProviderConfigSpec{Versions: versions}}
}

// v builds a version entry; endOfLife "" means no end-of-life date.
func v(version, endOfLife string) ArgoCDVersion {
	return ArgoCDVersion{Version: version, ChartVersion: "chart-" + version, EndOfLife: endOfLife}
}

func TestParseMinorLine(t *testing.T) {
	tests := []struct {
		in   string
		want minorLine
		ok   bool
	}{
		{"v3.5", minorLine{3, 5}, true},
		{"3.5", minorLine{3, 5}, true},
		{"v10.0", minorLine{10, 0}, true},
		{"v3.5.4", minorLine{}, false},
		{"v3", minorLine{}, false},
		{"v3.x", minorLine{}, false},
		{"v3.05", minorLine{}, false},
		{"v3.5-rc1", minorLine{}, false},
		{"", minorLine{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := parseMinorLine(tt.in)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("parseMinorLine(%q) = %v, %v; want %v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestEndOfLifeDate(t *testing.T) {
	jan15 := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		in      string
		want    time.Time
		found   bool
		wantErr bool
	}{
		{"no date", "", time.Time{}, false, false},
		{"valid date is 00:00 UTC", "15.01.2027", jan15, true, false},
		{"invalid calendar date", "31.02.2027", time.Time{}, false, true},
		{"wrong format", "2027-01-15", time.Time{}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := v("v3.5", tt.in).EndOfLifeDate()
			if (err != nil) != tt.wantErr || found != tt.found || !got.Equal(tt.want) {
				t.Fatalf("EndOfLifeDate(%q) = %v, %v, %v; want %v, %v, err=%v", tt.in, got, found, err, tt.want, tt.found, tt.wantErr)
			}
		})
	}
}

func TestClosestSupportedUpgrade(t *testing.T) {
	tests := []struct {
		name    string
		pc      *ProviderConfig
		current string
		want    string
		ok      bool
	}{
		{
			name:    "next minor",
			pc:      pcWith(v("v3.5", "01.01.2027"), v("v3.6", ""), v("v3.7", "")),
			current: "v3.5",
			want:    "v3.6",
			ok:      true,
		},
		{
			name:    "skips minor with end-of-life date",
			pc:      pcWith(v("v3.5", "01.01.2027"), v("v3.6", "01.01.2027"), v("v3.7", "")),
			current: "v3.5",
			want:    "v3.7",
			ok:      true,
		},
		{
			name:    "lowest higher line, whatever the list order",
			pc:      pcWith(v("v3.8", ""), v("v3.5", "01.01.2027"), v("v3.7", "")),
			current: "v3.5",
			want:    "v3.7",
			ok:      true,
		},
		{
			name:    "minor 10 is higher than minor 9",
			pc:      pcWith(v("v3.9", "01.01.2027"), v("v3.10", "")),
			current: "v3.9",
			want:    "v3.10",
			ok:      true,
		},
		{
			name:    "crosses major",
			pc:      pcWith(v("v3.7", "01.01.2027"), v("v4.0", ""), v("v4.1", "")),
			current: "v3.7",
			want:    "v4.0",
			ok:      true,
		},
		{
			name:    "never downgrades",
			pc:      pcWith(v("v3.4", ""), v("v3.5", "01.01.2027")),
			current: "v3.5",
			ok:      false,
		},
		{
			name:    "no supported successor",
			pc:      pcWith(v("v3.5", "01.01.2027"), v("v3.6", "01.01.2027")),
			current: "v3.5",
			ok:      false,
		},
		{
			name:    "entries that are not a minor line are never chosen",
			pc:      pcWith(v("v3.5", "01.01.2027"), v("v3.6.2", ""), v("custom", "")),
			current: "v3.5",
			ok:      false,
		},
		{
			name:    "current is not a minor line",
			pc:      pcWith(v("v3.6", "")),
			current: "v3.5.4",
			ok:      false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.pc.ClosestSupportedUpgrade(tt.current)
			if ok != tt.ok || got.Version != tt.want {
				t.Fatalf("ClosestSupportedUpgrade(%q) = %q, %v; want %q, %v", tt.current, got.Version, ok, tt.want, tt.ok)
			}
		})
	}
}
