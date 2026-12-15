package argocd

import (
	"errors"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

// Ready condition reasons used while the version in use is deprecated.
const (
	ReasonVersionDeprecated = "VersionDeprecated"
	ReasonUpgradeBlocked    = "UpgradeBlocked"
)

// ErrVersionNotOffered means the requested version (or a newer patch of it)
// is not offered by the ProviderConfig.
var ErrVersionNotOffered = errors.New("version not offered")

// VersionDecision is the result of ResolveVersion.
type VersionDecision struct {
	// Version is the ProviderConfig entry to install. If it differs from
	// spec.version, the controller writes it back into spec.version.
	Version apiv1alpha1.ArgoCDVersion
	// Notice is the deprecation notice to store in status; nil clears it.
	Notice *apiv1alpha1.DeprecationNotice
	// ShowBanner is true while a deprecated version is running, so the
	// tenant is warned in the Argo CD UI.
	ShowBanner bool
	// Blocked is true when the deadline has passed but no supported
	// successor exists. The current version keeps running.
	Blocked bool
}

// ResolveVersion applies the update strategy to the requested version:
//   - patches are always rolled to the newest configured patch of the minor;
//   - a deprecated minor starts a one-month notice (kept across reconciles);
//   - after the deadline the closest higher supported version is chosen;
//   - clearing the deprecated flag cancels the notice.
//
// After a forced move the expired notice is kept while its line stays
// deprecated. So if GitOps puts the old version back into spec.version, the
// provider upgrades again at once instead of granting a new month.
//
// It is a pure function so the policy can be tested without clusters.
func ResolveVersion(pc *apiv1alpha1.ProviderConfig, requested string, current *apiv1alpha1.DeprecationNotice, now time.Time) (VersionDecision, error) {
	version, ok := pc.LatestPatch(requested)
	if !ok {
		return VersionDecision{}, ErrVersionNotOffered
	}

	deprecated, err := pc.IsMinorDeprecated(version.Version)
	if err != nil {
		return VersionDecision{}, err
	}
	line, parsed := apiv1alpha1.MinorLine(version.Version)
	if !deprecated || !parsed {
		notice, err := keepNotice(pc, current)
		if err != nil {
			return VersionDecision{}, err
		}
		return VersionDecision{Version: version, Notice: notice}, nil
	}

	// Keep the existing deadline for this minor line; start a new one if the
	// tenant had no notice yet or moved to another (also deprecated) line.
	notice := current
	if notice == nil || notice.DeprecatedVersion != line {
		notice = &apiv1alpha1.DeprecationNotice{
			DeprecatedVersion: line,
			UpgradeAfter:      metav1.NewTime(apiv1alpha1.AddOneMonth(now)),
		}
	}

	if now.Before(notice.UpgradeAfter.Time) {
		return VersionDecision{Version: version, Notice: notice, ShowBanner: true}, nil
	}

	target, ok := pc.ClosestSupportedUpgrade(version.Version)
	if !ok {
		return VersionDecision{Version: version, Notice: notice, ShowBanner: true, Blocked: true}, nil
	}
	return VersionDecision{Version: target, Notice: notice}, nil
}

// keepNotice returns the current notice while its minor line is still
// deprecated, and nil once the operator has cleared the flag.
func keepNotice(pc *apiv1alpha1.ProviderConfig, current *apiv1alpha1.DeprecationNotice) (*apiv1alpha1.DeprecationNotice, error) {
	if current == nil {
		return nil, nil
	}
	// The notice stores a minor line ("v3.5"); any patch of it identifies
	// the same line for IsMinorDeprecated.
	deprecated, err := pc.IsMinorDeprecated(current.DeprecatedVersion + ".0")
	if err != nil || !deprecated {
		return nil, err
	}
	return current, nil
}

// BannerMessage returns the text for the Argo CD UI banner, or "" when no
// banner should be shown.
func BannerMessage(d VersionDecision) string {
	switch {
	case !d.ShowBanner || d.Notice == nil:
		return ""
	case d.Blocked:
		return fmt.Sprintf("Argo CD %s is no longer supported. Please update spec.version of your ArgoCD resource to a supported version.",
			d.Notice.DeprecatedVersion)
	}
	return fmt.Sprintf("Argo CD %s is no longer supported. Please update spec.version of your ArgoCD resource to a supported version before %s. After that date it is upgraded automatically.",
		d.Notice.DeprecatedVersion, d.Notice.UpgradeAfter.UTC().Format("2006-01-02 15:04 MST"))
}

// ReadyMessage returns the Ready condition reason and message for a decision,
// or empty strings when the default Ready condition should be used.
func ReadyMessage(d VersionDecision) (reason, message string) {
	switch {
	case d.Blocked:
		return ReasonUpgradeBlocked, fmt.Sprintf("version line %s is deprecated and its deadline %s has passed, but no supported newer version is offered",
			d.Notice.DeprecatedVersion, d.Notice.UpgradeAfter.UTC().Format(time.RFC3339))
	case d.ShowBanner:
		return ReasonVersionDeprecated, fmt.Sprintf("version line %s is deprecated; update spec.version before %s, otherwise it is upgraded automatically",
			d.Notice.DeprecatedVersion, d.Notice.UpgradeAfter.UTC().Format(time.RFC3339))
	}
	return "", ""
}
