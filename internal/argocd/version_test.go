package argocd

import (
	"errors"
	"testing"
	"time"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

func TestResolveVersion(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	pc := func(versions ...apiv1alpha1.ArgoCDVersion) *apiv1alpha1.ProviderConfig {
		return &apiv1alpha1.ProviderConfig{Spec: apiv1alpha1.ProviderConfigSpec{Versions: versions}}
	}
	// ver builds an entry; eol "" means no end-of-life date.
	ver := func(version, eol string) apiv1alpha1.ArgoCDVersion {
		return apiv1alpha1.ArgoCDVersion{Version: version, ChartVersion: "c", EndOfLife: eol}
	}
	const future, past = "15.01.2027", "01.12.2026"

	supported := pc(ver("v3.5.4", ""), ver("v3.5.6", ""), ver("v3.6.2", ""))
	eolFuture := pc(ver("v3.5.6", future), ver("v3.6.0", ""), ver("v3.6.2", ""), ver("v3.7.0", ""))
	eolPast := pc(ver("v3.5.6", past), ver("v3.6.0", ""), ver("v3.6.2", ""), ver("v3.7.0", ""))

	tests := []struct {
		name        string
		pc          *apiv1alpha1.ProviderConfig
		requested   string
		wantVersion string
		wantBanner  bool
		wantBlocked bool
		wantErr     error
		wantAnyErr  bool
	}{
		{name: "supported: patch is rolled", pc: supported, requested: "v3.5.4", wantVersion: "v3.5.6"},
		{name: "unknown version", pc: supported, requested: "v3.9.0", wantErr: ErrVersionNotOffered},
		{name: "invalid date", pc: pc(ver("v3.5.6", "31.02.2027")), requested: "v3.5.6", wantAnyErr: true},
		{name: "end of life in the future: banner, no move", pc: eolFuture, requested: "v3.5.6", wantVersion: "v3.5.6", wantBanner: true},
		{name: "end of life in the future: patch still rolled", pc: pc(ver("v3.5.4", ""), ver("v3.5.6", future)), requested: "v3.5.4", wantVersion: "v3.5.6", wantBanner: true},
		{name: "end of life passed: lowest higher line without date, newest patch", pc: eolPast, requested: "v3.5.6", wantVersion: "v3.6.2"},
		{name: "end of life exactly now: upgrade", pc: pc(ver("v3.5.6", "15.12.2026"), ver("v3.6.2", "")), requested: "v3.5.6", wantVersion: "v3.6.2"},
		{name: "higher line with a date is skipped", pc: pc(ver("v3.5.6", past), ver("v3.6.2", future), ver("v3.7.0", "")), requested: "v3.5.6", wantVersion: "v3.7.0"},
		{name: "no higher line without date: blocked", pc: pc(ver("v3.5.6", past), ver("v3.6.2", future)), requested: "v3.5.6", wantVersion: "v3.5.6", wantBanner: true, wantBlocked: true},
		{name: "GitOps revert after the date: upgraded again", pc: eolPast, requested: "v3.5.4", wantVersion: "v3.6.2"},
		{name: "running the successor: no banner", pc: eolPast, requested: "v3.6.2", wantVersion: "v3.6.2"},
		{name: "date removed: back to normal", pc: supported, requested: "v3.5.6", wantVersion: "v3.5.6"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveVersion(tt.pc, tt.requested, now)
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			case tt.wantAnyErr:
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			case err != nil:
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Version.Version != tt.wantVersion {
				t.Errorf("version = %q, want %q", got.Version.Version, tt.wantVersion)
			}
			if got.ShowBanner != tt.wantBanner {
				t.Errorf("showBanner = %v, want %v", got.ShowBanner, tt.wantBanner)
			}
			if got.Blocked != tt.wantBlocked {
				t.Errorf("blocked = %v, want %v", got.Blocked, tt.wantBlocked)
			}
		})
	}
}

func TestBannerAndReadyMessage(t *testing.T) {
	eol := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		d          VersionDecision
		wantBanner string
		wantReason string
	}{
		{"supported", VersionDecision{}, "", ""},
		{"end of life scheduled", VersionDecision{Line: "v3.5", EndOfLife: eol, ShowBanner: true},
			"Argo CD v3.5 reaches its end of life on 15.01.2027. Please update spec.version of your ArgoCD resource to a supported version before that date. After that date it is upgraded automatically.",
			ReasonVersionDeprecated},
		{"blocked", VersionDecision{Line: "v3.5", EndOfLife: eol, ShowBanner: true, Blocked: true},
			"Argo CD v3.5 reached its end of life on 15.01.2027. Please update spec.version of your ArgoCD resource to a supported version.",
			ReasonUpgradeBlocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BannerMessage(tt.d); got != tt.wantBanner {
				t.Errorf("BannerMessage() = %q\nwant %q", got, tt.wantBanner)
			}
			if reason, _ := ReadyMessage(tt.d); reason != tt.wantReason {
				t.Errorf("ReadyMessage() reason = %q, want %q", reason, tt.wantReason)
			}
		})
	}
}
