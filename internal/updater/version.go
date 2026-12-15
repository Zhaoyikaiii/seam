// SPDX-License-Identifier: GPL-2.0-only

package updater

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	ErrInvalidTag          = errors.New("invalid_tag")
	ErrUnsupportedPlatform = errors.New("unsupported_platform")
)

type semver struct {
	major int
	minor int
	patch int
	pre   []string
}

// NormalizeTag parses a release tag such as "v0.2.1", "0.2.1", or "v0.3.0-beta.1"
// and returns the canonical tag ("v" + version) and clean version string.
func NormalizeTag(raw string) (tag, version string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", ErrInvalidTag
	}
	v := strings.TrimPrefix(s, "v")
	if v == "" || strings.HasPrefix(v, "v") {
		return "", "", ErrInvalidTag
	}
	if _, err := parseSemver(v); err != nil {
		return "", "", ErrInvalidTag
	}
	return "v" + v, v, nil
}

// CompareVersion compares two semantic versions (with or without leading "v").
// Returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareVersion(a, b string) int {
	va, errA := parseSemver(strings.TrimPrefix(strings.TrimSpace(a), "v"))
	vb, errB := parseSemver(strings.TrimPrefix(strings.TrimSpace(b), "v"))
	if errA != nil && errB != nil {
		return strings.Compare(a, b)
	}
	if errA != nil {
		return -1
	}
	if errB != nil {
		return 1
	}
	if va.major != vb.major {
		return cmpInt(va.major, vb.major)
	}
	if va.minor != vb.minor {
		return cmpInt(va.minor, vb.minor)
	}
	if va.patch != vb.patch {
		return cmpInt(va.patch, vb.patch)
	}
	if len(va.pre) == 0 && len(vb.pre) == 0 {
		return 0
	}
	if len(va.pre) == 0 {
		return 1
	}
	if len(vb.pre) == 0 {
		return -1
	}
	limit := min(len(va.pre), len(vb.pre))
	for i := range limit {
		pa, pb := va.pre[i], vb.pre[i]
		if pa == pb {
			continue
		}
		na, numA := parseNonNegInt(pa)
		nb, numB := parseNonNegInt(pb)
		switch {
		case numA && numB:
			return cmpInt(na, nb)
		case numA:
			return -1
		case numB:
			return 1
		default:
			return strings.Compare(pa, pb)
		}
	}
	return cmpInt(len(va.pre), len(vb.pre))
}

func parseSemver(v string) (semver, error) {
	if v == "" || len(v) > 64 {
		return semver{}, ErrInvalidTag
	}
	if strings.ContainsAny(v, "/\\ \t\r\n?#%") {
		return semver{}, ErrInvalidTag
	}
	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		build := v[idx+1:]
		if !validDotIdentifiers(build, false) {
			return semver{}, ErrInvalidTag
		}
		v = v[:idx]
	}
	var pre []string
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		preStr := v[idx+1:]
		if !validDotIdentifiers(preStr, true) {
			return semver{}, ErrInvalidTag
		}
		pre = strings.Split(preStr, ".")
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return semver{}, ErrInvalidTag
	}
	major, ok1 := parseCoreNum(parts[0])
	minor, ok2 := parseCoreNum(parts[1])
	patch, ok3 := parseCoreNum(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return semver{}, ErrInvalidTag
	}
	return semver{major: major, minor: minor, patch: patch, pre: pre}, nil
}

func parseCoreNum(s string) (int, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	return parseNonNegInt(s)
}

func parseNonNegInt(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func validDotIdentifiers(s string, checkNumericLeadingZero bool) bool {
	if s == "" {
		return false
	}
	for part := range strings.SplitSeq(s, ".") {
		if part == "" {
			return false
		}
		allDigits := true
		for i := 0; i < len(part); i++ {
			c := part[i]
			isDigit := c >= '0' && c <= '9'
			isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
			if !isDigit && !isAlpha && c != '-' {
				return false
			}
			if !isDigit {
				allDigits = false
			}
		}
		if checkNumericLeadingZero && allDigits && len(part) > 1 && part[0] == '0' {
			return false
		}
	}
	return true
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// AssetNameForPlatform returns the expected GitHub Release archive name for the
// given OS, architecture, and clean version string (without leading "v").
func AssetNameForPlatform(goos, goarch, version string) (string, error) {
	switch goos + "/" + goarch {
	case "darwin/arm64":
		return fmt.Sprintf("DeskflowGo-%s-macOS-arm64.zip", version), nil
	case "windows/amd64":
		return fmt.Sprintf("DeskflowGo-%s-Windows-x64.zip", version), nil
	default:
		return "", ErrUnsupportedPlatform
	}
}
