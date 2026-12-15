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

func TestParseVersion(t *testing.T) {
	tests := []struct {
		in   string
		want semVersion
		ok   bool
	}{
		{"v3.5.4", semVersion{3, 5, 4}, true},
		{"3.5.4", semVersion{3, 5, 4}, true},
		{"v10.0.12", semVersion{10, 0, 12}, true},
		{"v3.5", semVersion{}, false},
		{"v3.5.4-rc1", semVersion{}, false},
		{"v3.5.x", semVersion{}, false},
		{"v3.05.4", semVersion{}, false},
		{"", semVersion{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := parseVersion(tt.in)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("parseVersion(%q) = %v, %v; want %v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestMinorLine(t *testing.T) {
	if got, ok := MinorLine("3.6.1"); !ok || got != "v3.6" {
		t.Fatalf("MinorLine(3.6.1) = %q, %v; want v3.6, true", got, ok)
	}
	if _, ok := MinorLine("latest"); ok {
		t.Fatal("MinorLine(latest) should fail")
	}
}

func TestLatestPatch(t *testing.T) {
	pc := pcWith(
		v("v3.5.4", ""),
		v("v3.5.6", ""),
		v("v3.6.0", ""),
		v("v3.6.2", ""),
		v("custom-build", ""),
	)
	tests := []struct {
		name      string
		requested string
		want      string
		ok        bool
	}{
		{"rolls to newest patch", "v3.5.4", "v3.5.6", true},
		{"already newest", "v3.5.6", "v3.5.6", true},
		{"requested patch no longer listed", "v3.5.5", "v3.5.6", true},
		{"no prefix in request", "3.6.0", "v3.6.2", true},
		{"never downgrades a patch", "v3.5.9", "", false},
		{"unknown minor", "v3.7.0", "", false},
		{"unparseable uses exact match", "custom-build", "custom-build", true},
		{"unparseable without match", "v3.5", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := pc.LatestPatch(tt.requested)
			if ok != tt.ok || got.Version != tt.want {
				t.Fatalf("LatestPatch(%q) = %q, %v; want %q, %v", tt.requested, got.Version, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestEndOfLife(t *testing.T) {
	jan15 := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		pc      *ProviderConfig
		version string
		want    time.Time
		found   bool
		wantErr bool
	}{
		{"no date", pcWith(v("v3.5.4", ""), v("v3.5.6", "")), "v3.5.4", time.Time{}, false, false},
		{"date on one entry applies to the line", pcWith(v("v3.5.4", ""), v("v3.5.6", "15.01.2027")), "v3.5.1", jan15, true, false},
		{"earliest date wins", pcWith(v("v3.5.4", "20.02.2027"), v("v3.5.6", "15.01.2027")), "v3.5.6", jan15, true, false},
		{"other line has a date", pcWith(v("v3.5.4", ""), v("v3.6.0", "15.01.2027")), "v3.5.4", time.Time{}, false, false},
		{"invalid calendar date", pcWith(v("v3.5.4", "31.02.2027")), "v3.5.4", time.Time{}, false, true},
		{"unparseable version", pcWith(v("v3.5.4", "15.01.2027")), "custom", time.Time{}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := tt.pc.EndOfLife(tt.version)
			if (err != nil) != tt.wantErr || found != tt.found || !got.Equal(tt.want) {
				t.Fatalf("EndOfLife(%q) = %v, %v, %v; want %v, %v, err=%v", tt.version, got, found, err, tt.want, tt.found, tt.wantErr)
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
			name:    "next minor, newest patch",
			pc:      pcWith(v("v3.5.6", "01.01.2027"), v("v3.6.0", ""), v("v3.6.2", ""), v("v3.7.1", "")),
			current: "v3.5.6",
			want:    "v3.6.2",
			ok:      true,
		},
		{
			name:    "skips minor with end-of-life date",
			pc:      pcWith(v("v3.5.6", "01.01.2027"), v("v3.6.2", "01.01.2027"), v("v3.7.1", "")),
			current: "v3.5.6",
			want:    "v3.7.1",
			ok:      true,
		},
		{
			name:    "crosses major",
			pc:      pcWith(v("v3.7.1", "01.01.2027"), v("v4.0.3", ""), v("v4.1.0", "")),
			current: "v3.7.1",
			want:    "v4.0.3",
			ok:      true,
		},
		{
			name:    "never downgrades",
			pc:      pcWith(v("v3.4.9", ""), v("v3.5.6", "01.01.2027")),
			current: "v3.5.6",
			ok:      false,
		},
		{
			name:    "no supported successor",
			pc:      pcWith(v("v3.5.6", "01.01.2027"), v("v3.6.2", "01.01.2027")),
			current: "v3.5.6",
			ok:      false,
		},
		{
			name:    "a date on any entry excludes the whole line",
			pc:      pcWith(v("v3.5.6", "01.01.2027"), v("v3.6.0", ""), v("v3.6.2", "01.06.2027"), v("v3.7.1", "")),
			current: "v3.5.6",
			want:    "v3.7.1",
			ok:      true,
		},
		{
			name:    "unparseable current",
			pc:      pcWith(v("v3.6.2", "")),
			current: "custom",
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
