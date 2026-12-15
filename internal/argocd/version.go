package argocd

import (
	"errors"
	"fmt"
	"time"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

// Ready condition reasons used while the version in use has an end-of-life date.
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
	// Line is the minor line of Version that has an end-of-life date,
	// e.g. "v3.5". Empty when no banner is shown.
	Line string
	// EndOfLife is the end-of-life date of Line.
	EndOfLife time.Time
	// ShowBanner is true while a version with an end-of-life date is running.
	ShowBanner bool
	// Blocked is true when the end-of-life date has passed but no newer
	// minor line without an end-of-life date exists. The current version
	// keeps running.
	Blocked bool
}

// ResolveVersion applies the update strategy to the requested version:
//   - patches are always rolled to the newest configured patch of the minor;
//   - while the minor line has an end-of-life date in the future, the
//     version keeps running and a banner shows the date;
//   - from the end-of-life date on, the lowest higher minor line without an
//     end-of-life date is chosen (newest patch).
//
// The date is the same for every tenant and nothing is stored per tenant, so
// a GitOps revert or a new instance after the date is upgraded at once.
//
// It is a pure function so the policy can be tested without clusters.
func ResolveVersion(pc *apiv1alpha1.ProviderConfig, requested string, now time.Time) (VersionDecision, error) {
	version, ok := pc.LatestPatch(requested)
	if !ok {
		return VersionDecision{}, ErrVersionNotOffered
	}

	eol, hasEOL, err := pc.EndOfLife(version.Version)
	if err != nil {
		return VersionDecision{}, err
	}
	if !hasEOL {
		return VersionDecision{Version: version}, nil
	}
	line, _ := apiv1alpha1.MinorLine(version.Version)

	if now.Before(eol) {
		return VersionDecision{Version: version, Line: line, EndOfLife: eol, ShowBanner: true}, nil
	}
	target, ok := pc.ClosestSupportedUpgrade(version.Version)
	if !ok {
		return VersionDecision{Version: version, Line: line, EndOfLife: eol, ShowBanner: true, Blocked: true}, nil
	}
	return VersionDecision{Version: target}, nil
}

// BannerMessage returns the text for the Argo CD UI banner, or "" when no
// banner should be shown.
func BannerMessage(d VersionDecision) string {
	if !d.ShowBanner {
		return ""
	}
	date := d.EndOfLife.Format(apiv1alpha1.EndOfLifeLayout)
	if d.Blocked {
		return fmt.Sprintf("Argo CD %s reached its end of life on %s. Please update spec.version of your ArgoCD resource to a supported version.",
			d.Line, date)
	}
	return fmt.Sprintf("Argo CD %s reaches its end of life on %s. Please update spec.version of your ArgoCD resource to a supported version before that date. After that date it is upgraded automatically.",
		d.Line, date)
}

// ReadyMessage returns the Ready condition reason and message for a decision,
// or empty strings when the default Ready condition should be used.
func ReadyMessage(d VersionDecision) (reason, message string) {
	if !d.ShowBanner {
		return "", ""
	}
	date := d.EndOfLife.Format(apiv1alpha1.EndOfLifeLayout)
	if d.Blocked {
		return ReasonUpgradeBlocked, fmt.Sprintf("version line %s reached its end of life on %s, but no newer supported version is offered", d.Line, date)
	}
	return ReasonVersionDeprecated, fmt.Sprintf("version line %s reaches its end of life on %s; update spec.version before that date, otherwise it is upgraded automatically", d.Line, date)
}
