package install

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// A version is either a numbered release or a UTC nightly. The zero value
// represents an installation with no lower bound, including --reinstall.
type version struct {
	tag     string
	number  [3]uint64
	nightly time.Time
}

func parseVersion(tag string) (version, bool) {
	if strings.HasPrefix(tag, "v-") {
		t, err := time.Parse("v-2006-01-02-1504", tag)
		return version{tag: tag, nightly: t}, err == nil
	}
	var n [3]uint64
	_, err := fmt.Sscanf(tag, "v%d.%d.%d", &n[0], &n[1], &n[2])
	// Scanning alone accepts extra suffixes, whitespace and leading zeroes.
	if err != nil || fmt.Sprintf("v%d.%d.%d", n[0], n[1], n[2]) != tag {
		return version{}, false
	}
	return version{tag: tag, number: n}, true
}

func (v version) isNightly() bool {
	return strings.HasPrefix(v.tag, "v-")
}

// after orders versions on the same channel.
func (v version) after(other version) bool {
	if v.isNightly() {
		return v.nightly.After(other.nightly)
	}
	return slices.Compare(v.number[:], other.number[:]) > 0
}

func (v version) upgrades(current version, releases []githubRelease) (bool, error) {
	if current.tag == "" {
		return true, nil
	}
	if v.isNightly() == current.isNightly() {
		return v.after(current), nil
	}
	installed, err := current.releaseTime(releases)
	if err != nil {
		return false, err
	}
	candidate, err := v.releaseTime(releases)
	if err != nil {
		return false, err
	}
	return candidate.After(installed), nil
}

// Nightly releases disappear from GitHub after a few days. Their tags
// retain the build time, so compare both channels at minute precision.
func (v version) releaseTime(releases []githubRelease) (time.Time, error) {
	if v.isNightly() {
		return v.nightly, nil
	}
	for _, r := range releases {
		if !r.Draft && r.Tag == v.tag && !r.PublishedAt.IsZero() {
			return r.PublishedAt.Truncate(time.Minute), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot compare channels without the publication date of %s", v.tag)
}
