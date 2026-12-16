package argocd

import (
	"errors"
	"fmt"
	"time"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

// ErrVersionNotOffered means the requested version is not offered by the
// ProviderConfig.
var ErrVersionNotOffered = errors.New("version not offered")

// VersionDecision is the result of ResolveVersion.
type VersionDecision struct {
	// Version is the ProviderConfig entry to install. If it differs from
	// spec.version, the controller writes it back into spec.version.
	Version apiv1alpha1.ArgoCDVersion
	// EndOfLife is the end-of-life date of Version. It is only set while a
	// banner is shown; the zero value means no banner.
	EndOfLife time.Time
	// Blocked is true when the end-of-life date has passed but no higher
	// minor line without an end-of-life date exists. The current version
	// keeps running.
	Blocked bool
}

// ResolveVersion applies the end-of-life policy to the requested version.
// Versions are minor lines such as "v3.5"; patch updates are done by the
// operator inside the entry (chartVersion and image tag) and need no decision
// here.
//   - while the entry has no end-of-life date, or the date is in the future,
//     the requested version is installed (with a banner if a date is set);
//   - from the end-of-life date on, the lowest higher minor line without an
//     end-of-life date is chosen instead.
//
// The date is the same for every tenant and nothing is stored per tenant, so
// a GitOps revert or a new instance after the date is upgraded at once.
//
// It is a pure function so the policy can be tested without clusters.
func ResolveVersion(pc *apiv1alpha1.ProviderConfig, requested string, now time.Time) (VersionDecision, error) {
	version, ok := pc.SelectVersion(requested)
	if !ok {
		return VersionDecision{}, ErrVersionNotOffered
	}

	eol, hasEOL, err := version.EndOfLifeDate()
	if err != nil {
		return VersionDecision{}, err
	}
	if !hasEOL {
		return VersionDecision{Version: version}, nil
	}

	if now.Before(eol) {
		return VersionDecision{Version: version, EndOfLife: eol}, nil
	}
	target, ok := pc.ClosestSupportedUpgrade(version.Version)
	if !ok {
		return VersionDecision{Version: version, EndOfLife: eol, Blocked: true}, nil
	}
	return VersionDecision{Version: target}, nil
}

// BannerMessage returns the text for the Argo CD UI banner, or "" when no
// banner should be shown.
func BannerMessage(d VersionDecision) string {
	if d.EndOfLife.IsZero() {
		return ""
	}
	date := d.EndOfLife.Format(apiv1alpha1.EndOfLifeLayout)
	if d.Blocked {
		return fmt.Sprintf("Argo CD %s reached its end of life on %s. Please update spec.version of your ArgoCD resource to a supported version.",
			d.Version.Version, date)
	}
	return fmt.Sprintf("Argo CD %s reaches its end of life on %s. Please update spec.version of your ArgoCD resource to a supported version before that date. After that date it is upgraded automatically.",
		d.Version.Version, date)
}
