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

// EndOfLifeLayout is the Go time layout of ArgoCDVersion.EndOfLife (dd.mm.yyyy).
const EndOfLifeLayout = "02.01.2006"

// EndOfLife returns the end-of-life date (00:00 UTC) of the given version's
// minor line. If several entries of the line set a date, the earliest one
// applies, so adding a new patch without a date never cancels it. The second
// return value is false if no entry of the line sets a date. An unparseable
// date is an error.
func (o *ProviderConfig) EndOfLife(version string) (time.Time, bool, error) {
	target, ok := parseVersion(version)
	if !ok {
		return time.Time{}, false, nil
	}
	var (
		earliest time.Time
		found    bool
	)
	for _, v := range o.Spec.Versions {
		pv, ok := parseVersion(v.Version)
		if !ok || !pv.sameMinor(target) || v.EndOfLife == "" {
			continue
		}
		date, err := time.ParseInLocation(EndOfLifeLayout, v.EndOfLife, time.UTC)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("version %s has an invalid endOfLife %q, want dd.mm.yyyy", v.Version, v.EndOfLife)
		}
		if !found || date.Before(earliest) {
			earliest, found = date, true
		}
	}
	return earliest, found, nil
}

// ClosestSupportedUpgrade returns the newest patch of the lowest minor line
// above the given version's minor line that has no end-of-life date on any of
// its entries. It may cross a major version. The second return value is false
// if there is no such version or the given version cannot be parsed.
func (o *ProviderConfig) ClosestSupportedUpgrade(version string) (ArgoCDVersion, bool) {
	cur, ok := parseVersion(version)
	if !ok {
		return ArgoCDVersion{}, false
	}
	withEndOfLife := o.linesWithEndOfLife()
	var (
		best  ArgoCDVersion
		bestV semVersion
		found bool
	)
	for _, v := range o.Spec.Versions {
		pv, ok := parseVersion(v.Version)
		if !ok || withEndOfLife[[2]int{pv.major, pv.minor}] || !cur.minorLess(pv) {
			continue
		}
		if !found || pv.minorLess(bestV) || (pv.sameMinor(bestV) && pv.patch > bestV.patch) {
			best, bestV, found = v, pv, true
		}
	}
	return best, found
}

// linesWithEndOfLife returns the minor lines (major, minor) that have an
// end-of-life date on any of their entries.
func (o *ProviderConfig) linesWithEndOfLife() map[[2]int]bool {
	lines := map[[2]int]bool{}
	for _, v := range o.Spec.Versions {
		if pv, ok := parseVersion(v.Version); ok && v.EndOfLife != "" {
			lines[[2]int{pv.major, pv.minor}] = true
		}
	}
	return lines
}
