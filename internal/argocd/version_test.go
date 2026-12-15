package argocd

import (
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

func TestResolveVersion(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	inAMonth := metav1.NewTime(time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC))
	notice := func(line string, at metav1.Time) *apiv1alpha1.DeprecationNotice {
		return &apiv1alpha1.DeprecationNotice{DeprecatedVersion: line, UpgradeAfter: at}
	}
	pc := func(versions ...apiv1alpha1.ArgoCDVersion) *apiv1alpha1.ProviderConfig {
		return &apiv1alpha1.ProviderConfig{Spec: apiv1alpha1.ProviderConfigSpec{Versions: versions}}
	}
	ver := func(version string, deprecated bool) apiv1alpha1.ArgoCDVersion {
		return apiv1alpha1.ArgoCDVersion{Version: version, ChartVersion: "c", Deprecated: deprecated}
	}

	supported := pc(ver("v3.5.4", false), ver("v3.5.6", false), ver("v3.6.2", false))
	deprecated35 := pc(ver("v3.5.6", true), ver("v3.6.0", false), ver("v3.6.2", false), ver("v3.7.0", false))
	noSuccessor := pc(ver("v3.5.6", true))

	tests := []struct {
		name        string
		pc          *apiv1alpha1.ProviderConfig
		requested   string
		current     *apiv1alpha1.DeprecationNotice
		wantVersion string
		wantNotice  *apiv1alpha1.DeprecationNotice
		wantBlocked bool
		wantBanner  bool
		wantErr     error
		wantAnyErr  bool
	}{
		{
			name: "supported: patch is rolled", pc: supported, requested: "v3.5.4",
			wantVersion: "v3.5.6",
		},
		{
			name: "unknown version", pc: supported, requested: "v3.9.0",
			wantErr: ErrVersionNotOffered,
		},
		{
			name: "deprecated entries disagree", pc: pc(ver("v3.5.4", true), ver("v3.5.6", false)), requested: "v3.5.4",
			wantAnyErr: true,
		},
		{
			name: "deprecated: notice starts", pc: deprecated35, requested: "v3.5.6",
			wantVersion: "v3.5.6", wantNotice: notice("v3.5", inAMonth), wantBanner: true,
		},
		{
			name: "deprecated: existing deadline is kept", pc: deprecated35, requested: "v3.5.6",
			current:     notice("v3.5", metav1.NewTime(now.Add(time.Hour))),
			wantVersion: "v3.5.6", wantNotice: notice("v3.5", metav1.NewTime(now.Add(time.Hour))), wantBanner: true,
		},
		{
			name: "deprecated: notice for another line is replaced", pc: deprecated35, requested: "v3.5.6",
			current:     notice("v3.4", metav1.NewTime(now.Add(-time.Hour))),
			wantVersion: "v3.5.6", wantNotice: notice("v3.5", inAMonth), wantBanner: true,
		},
		{
			name: "deadline passed: closest higher minor, newest patch, notice kept", pc: deprecated35, requested: "v3.5.6",
			current:     notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
			wantVersion: "v3.6.2", wantNotice: notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
		},
		{
			name: "deadline exactly now: upgrade", pc: deprecated35, requested: "v3.5.6",
			current:     notice("v3.5", metav1.NewTime(now)),
			wantVersion: "v3.6.2", wantNotice: notice("v3.5", metav1.NewTime(now)),
		},
		{
			name: "after move: running successor keeps expired notice, no banner", pc: deprecated35, requested: "v3.6.2",
			current:     notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
			wantVersion: "v3.6.2", wantNotice: notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
		},
		{
			name: "after move: GitOps reverts spec, upgraded again at once", pc: deprecated35, requested: "v3.5.6",
			current:     notice("v3.5", metav1.NewTime(now.Add(-48*time.Hour))),
			wantVersion: "v3.6.2", wantNotice: notice("v3.5", metav1.NewTime(now.Add(-48*time.Hour))),
		},
		{
			name: "deadline passed, no successor: blocked", pc: noSuccessor, requested: "v3.5.6",
			current:     notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
			wantVersion: "v3.5.6", wantNotice: notice("v3.5", metav1.NewTime(now.Add(-time.Hour))), wantBlocked: true, wantBanner: true,
		},
		{
			name: "flag cleared: notice and forced move cancelled", pc: supported, requested: "v3.5.6",
			current:     notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
			wantVersion: "v3.5.6",
		},
		{
			name: "flag cleared after move: kept notice is removed", pc: supported, requested: "v3.6.2",
			current:     notice("v3.5", metav1.NewTime(now.Add(-time.Hour))),
			wantVersion: "v3.6.2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveVersion(tt.pc, tt.requested, tt.current, now)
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
			switch {
			case tt.wantNotice == nil && got.Notice != nil:
				t.Errorf("notice = %+v, want nil", got.Notice)
			case tt.wantNotice != nil && (got.Notice == nil ||
				got.Notice.DeprecatedVersion != tt.wantNotice.DeprecatedVersion ||
				!got.Notice.UpgradeAfter.Equal(&tt.wantNotice.UpgradeAfter)):
				t.Errorf("notice = %+v, want %+v", got.Notice, tt.wantNotice)
			}
		})
	}
}

func TestReadyMessage(t *testing.T) {
	n := &apiv1alpha1.DeprecationNotice{DeprecatedVersion: "v3.5", UpgradeAfter: metav1.NewTime(time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC))}
	if r, _ := ReadyMessage(VersionDecision{}); r != "" {
		t.Errorf("supported: reason = %q, want empty", r)
	}
	if r, _ := ReadyMessage(VersionDecision{Notice: n, ShowBanner: true}); r != ReasonVersionDeprecated {
		t.Errorf("deprecated: reason = %q", r)
	}
	if r, _ := ReadyMessage(VersionDecision{Notice: n, ShowBanner: true, Blocked: true}); r != ReasonUpgradeBlocked {
		t.Errorf("blocked: reason = %q", r)
	}
}

func TestBannerMessage(t *testing.T) {
	n := &apiv1alpha1.DeprecationNotice{DeprecatedVersion: "v3.5", UpgradeAfter: metav1.NewTime(time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC))}
	tests := []struct {
		name string
		d    VersionDecision
		want string
	}{
		{"supported", VersionDecision{}, ""},
		{"after forced move: notice kept, no banner", VersionDecision{Notice: n}, ""},
		{"deprecated", VersionDecision{Notice: n, ShowBanner: true},
			"Argo CD v3.5 is no longer supported. Please update spec.version of your ArgoCD resource to a supported version before 2027-01-15 10:00 UTC. After that date it is upgraded automatically."},
		{"blocked", VersionDecision{Notice: n, ShowBanner: true, Blocked: true},
			"Argo CD v3.5 is no longer supported. Please update spec.version of your ArgoCD resource to a supported version."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BannerMessage(tt.d); got != tt.want {
				t.Errorf("BannerMessage() = %q\nwant %q", got, tt.want)
			}
		})
	}
}
