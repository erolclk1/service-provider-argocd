package v1alpha1

import (
	"testing"
	"time"
)

func pcWith(versions ...ArgoCDVersion) *ProviderConfig {
	return &ProviderConfig{Spec: ProviderConfigSpec{Versions: versions}}
}

func v(version string, deprecated bool) ArgoCDVersion {
	return ArgoCDVersion{Version: version, ChartVersion: "chart-" + version, Deprecated: deprecated}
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
		v("v3.5.4", false),
		v("v3.5.6", false),
		v("v3.6.0", false),
		v("v3.6.2", false),
		v("custom-build", false),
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

func TestIsMinorDeprecated(t *testing.T) {
	tests := []struct {
		name    string
		pc      *ProviderConfig
		version string
		want    bool
		wantErr bool
	}{
		{"not deprecated", pcWith(v("v3.5.4", false), v("v3.5.6", false)), "v3.5.4", false, false},
		{"deprecated", pcWith(v("v3.5.4", true), v("v3.5.6", true)), "v3.5.1", true, false},
		{"other minor deprecated", pcWith(v("v3.5.4", false), v("v3.6.0", true)), "v3.5.4", false, false},
		{"entries disagree", pcWith(v("v3.5.4", true), v("v3.5.6", false)), "v3.5.4", false, true},
		{"no entries for minor", pcWith(v("v3.6.0", true)), "v3.5.4", false, false},
		{"unparseable", pcWith(v("v3.5.4", true)), "custom", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.pc.IsMinorDeprecated(tt.version)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("IsMinorDeprecated(%q) = %v, %v; want %v, err=%v", tt.version, got, err, tt.want, tt.wantErr)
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
			pc:      pcWith(v("v3.5.6", true), v("v3.6.0", false), v("v3.6.2", false), v("v3.7.1", false)),
			current: "v3.5.6",
			want:    "v3.6.2",
			ok:      true,
		},
		{
			name:    "skips deprecated minor",
			pc:      pcWith(v("v3.5.6", true), v("v3.6.2", true), v("v3.7.1", false)),
			current: "v3.5.6",
			want:    "v3.7.1",
			ok:      true,
		},
		{
			name:    "crosses major",
			pc:      pcWith(v("v3.7.1", true), v("v4.0.3", false), v("v4.1.0", false)),
			current: "v3.7.1",
			want:    "v4.0.3",
			ok:      true,
		},
		{
			name:    "never downgrades",
			pc:      pcWith(v("v3.4.9", false), v("v3.5.6", true)),
			current: "v3.5.6",
			ok:      false,
		},
		{
			name:    "no supported successor",
			pc:      pcWith(v("v3.5.6", true), v("v3.6.2", true)),
			current: "v3.5.6",
			ok:      false,
		},
		{
			name:    "unparseable current",
			pc:      pcWith(v("v3.6.2", false)),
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

func TestAddOneMonth(t *testing.T) {
	cet := time.FixedZone("CET", 3600)
	tests := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{"mid month", time.Date(2026, 3, 15, 10, 30, 0, 0, time.UTC), time.Date(2026, 4, 15, 10, 30, 0, 0, time.UTC)},
		{"jan 31 to feb 28", time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC), time.Date(2027, 2, 28, 12, 0, 0, 0, time.UTC)},
		{"jan 31 leap year", time.Date(2028, 1, 31, 12, 0, 0, 0, time.UTC), time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC)},
		{"may 31 to june 30", time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)},
		{"december to january", time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC), time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)},
		{"converts to UTC", time.Date(2026, 4, 1, 0, 30, 0, 0, cet), time.Date(2026, 4, 30, 23, 30, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AddOneMonth(tt.in); !got.Equal(tt.want) {
				t.Fatalf("AddOneMonth(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
