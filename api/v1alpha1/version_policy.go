package v1alpha1

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// minorLine is a parsed "vMAJOR.MINOR" (the "v" is optional). It is only used
// for ordering; the original string is always kept as-is.
type minorLine struct {
	major, minor int
}

// parseMinorLine parses "v3.5" or "3.5". Anything else (full versions such as
// "v3.5.4", pre-releases, free text) is rejected, so such entries are only ever
// selected by exact match and never chosen as an automatic upgrade target.
func parseMinorLine(s string) (minorLine, bool) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 2 {
		return minorLine{}, false
	}
	var n [2]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p != strconv.Itoa(v) {
			return minorLine{}, false
		}
		n[i] = v
	}
	return minorLine{major: n[0], minor: n[1]}, true
}

func (l minorLine) less(o minorLine) bool {
	if l.major != o.major {
		return l.major < o.major
	}
	return l.minor < o.minor
}

// EndOfLifeLayout is the Go time layout of ArgoCDVersion.EndOfLife (dd.mm.yyyy).
const EndOfLifeLayout = "02.01.2006"

// EndOfLifeDate returns the end-of-life date (00:00 UTC) of this entry. The
// second return value is false if the entry sets no date. An unparseable date
// is an error.
func (v ArgoCDVersion) EndOfLifeDate() (time.Time, bool, error) {
	if v.EndOfLife == "" {
		return time.Time{}, false, nil
	}
	date, err := time.ParseInLocation(EndOfLifeLayout, v.EndOfLife, time.UTC)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("version %s has an invalid endOfLife %q, want dd.mm.yyyy", v.Version, v.EndOfLife)
	}
	return date, true, nil
}

// ClosestSupportedUpgrade returns the entry of the lowest minor line above the
// given version's minor line that has no end-of-life date. It may cross a major
// version. The second return value is false if there is no such entry or the
// given version is not a "vMAJOR.MINOR" line.
func (o *ProviderConfig) ClosestSupportedUpgrade(version string) (ArgoCDVersion, bool) {
	cur, ok := parseMinorLine(version)
	if !ok {
		return ArgoCDVersion{}, false
	}
	var (
		best  ArgoCDVersion
		bestL minorLine
		found bool
	)
	for _, v := range o.Spec.Versions {
		l, ok := parseMinorLine(v.Version)
		if !ok || v.EndOfLife != "" || !cur.less(l) {
			continue
		}
		if !found || l.less(bestL) {
			best, bestL, found = v, l, true
		}
	}
	return best, found
}
