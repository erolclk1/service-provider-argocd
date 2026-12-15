package v1alpha1

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// semVersion is a parsed "vMAJOR.MINOR.PATCH" (the "v" is optional). It is
// only used for comparing; the original string is always kept as-is because it
// is also used as an image tag.
type semVersion struct {
	major, minor, patch int
}

// parseVersion parses "v3.5.4" or "3.5.4". Anything else (pre-releases,
// build suffixes, missing parts) is rejected, so such entries are only ever
// selected by exact match and never chosen automatically.
func parseVersion(s string) (semVersion, bool) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 {
		return semVersion{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p != strconv.Itoa(v) {
			return semVersion{}, false
		}
		n[i] = v
	}
	return semVersion{major: n[0], minor: n[1], patch: n[2]}, true
}

func (v semVersion) sameMinor(o semVersion) bool {
	return v.major == o.major && v.minor == o.minor
}

// minorLess reports whether v's minor line is lower than o's.
func (v semVersion) minorLess(o semVersion) bool {
	if v.major != o.major {
		return v.major < o.major
	}
	return v.minor < o.minor
}

// minorLine returns the minor line in the "vMAJOR.MINOR" form, e.g. "v3.5".
func (v semVersion) minorLine() string {
	return fmt.Sprintf("v%d.%d", v.major, v.minor)
}

// MinorLine returns the minor line of a version, e.g. "v3.5" for "v3.5.4".
// The second return value is false if the version cannot be parsed.
func MinorLine(version string) (string, bool) {
	v, ok := parseVersion(version)
	if !ok {
		return "", false
	}
	return v.minorLine(), true
}

// LatestPatch returns the newest configured patch in the same minor line as
// the requested version. It never returns a lower patch than requested. If the
// requested version cannot be parsed it falls back to an exact match.
func (o *ProviderConfig) LatestPatch(requestedVersion string) (ArgoCDVersion, bool) {
	req, ok := parseVersion(requestedVersion)
	if !ok {
		return o.SelectVersion(requestedVersion)
	}
	best, found := ArgoCDVersion{}, false
	bestPatch := req.patch
	for _, v := range o.Spec.Versions {
		pv, ok := parseVersion(v.Version)
		if !ok || !pv.sameMinor(req) || pv.patch < bestPatch {
			continue
		}
		if !found || pv.patch > bestPatch {
			best, bestPatch, found = v, pv.patch, true
		}
	}
	return best, found
}

// IsMinorDeprecated reports whether the minor line of the given version is
// deprecated. All entries of a minor line must agree on Deprecated, otherwise
// an error is returned. A minor line without any entries is not deprecated.
func (o *ProviderConfig) IsMinorDeprecated(version string) (bool, error) {
	target, ok := parseVersion(version)
	if !ok {
		return false, nil
	}
	seen, deprecated := false, false
	for _, v := range o.Spec.Versions {
		pv, ok := parseVersion(v.Version)
		if !ok || !pv.sameMinor(target) {
			continue
		}
		if seen && v.Deprecated != deprecated {
			return false, fmt.Errorf("versions of minor line %s disagree on deprecated", target.minorLine())
		}
		seen, deprecated = true, v.Deprecated
	}
	return deprecated, nil
}

// ClosestSupportedUpgrade returns the newest patch of the lowest supported
// (not deprecated) minor line above the given version's minor line. It may
// cross a major version. The second return value is false if there is no such
// version or the given version cannot be parsed.
func (o *ProviderConfig) ClosestSupportedUpgrade(version string) (ArgoCDVersion, bool) {
	cur, ok := parseVersion(version)
	if !ok {
		return ArgoCDVersion{}, false
	}
	var (
		best  ArgoCDVersion
		bestV semVersion
		found bool
	)
	for _, v := range o.Spec.Versions {
		pv, ok := parseVersion(v.Version)
		if !ok || v.Deprecated || !cur.minorLess(pv) {
			continue
		}
		if !found || pv.minorLess(bestV) || (pv.sameMinor(bestV) && pv.patch > bestV.patch) {
			best, bestV, found = v, pv, true
		}
	}
	return best, found
}

// AddOneMonth returns t plus one calendar month in UTC, keeping the time of
// day. If the next month is shorter, the last day of that month is used, e.g.
// January 31 becomes February 28 (or 29 in a leap year).
func AddOneMonth(t time.Time) time.Time {
	t = t.UTC()
	y, m, d := t.Date()
	firstOfNext := time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)
	lastDay := firstOfNext.AddDate(0, 1, -1).Day()
	if d > lastDay {
		d = lastDay
	}
	return time.Date(firstOfNext.Year(), firstOfNext.Month(), d,
		t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}
