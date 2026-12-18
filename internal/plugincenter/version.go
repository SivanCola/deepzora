package plugincenter

import (
	"fmt"
	"strings"

	"golang.org/x/mod/semver"
)

type versionTerm struct {
	op  string
	ver string
}

type constraint struct {
	terms []versionTerm
}

func normalizeVersion(v string) (string, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || !semver.IsValid("v"+v) {
		return "", fmt.Errorf("invalid semver %q", v)
	}
	canonical := strings.TrimPrefix(semver.Canonical("v"+v), "v")
	if canonical != v {
		return "", fmt.Errorf("semver %q must use canonical form %q", v, canonical)
	}
	return v, nil
}

func compareVersions(a, b string) int {
	return semver.Compare("v"+strings.TrimPrefix(a, "v"), "v"+strings.TrimPrefix(b, "v"))
}

type parsedConstraint struct {
	or []constraint
}

func parseConstraint(raw string) (parsedConstraint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" {
		return parsedConstraint{}, nil
	}
	var result parsedConstraint
	for _, part := range strings.Split(raw, "||") {
		part = strings.TrimSpace(part)
		if part == "" {
			return parsedConstraint{}, fmt.Errorf("empty constraint alternative")
		}
		var c constraint
		fields := strings.Fields(strings.ReplaceAll(part, ",", " "))
		for _, field := range fields {
			term, err := parseTerm(field)
			if err != nil {
				return parsedConstraint{}, err
			}
			c.terms = append(c.terms, term)
		}
		result.or = append(result.or, c)
	}
	return result, nil
}

func parseTerm(field string) (versionTerm, error) {
	field = strings.TrimSpace(field)
	if field == "*" {
		return versionTerm{op: "*"}, nil
	}
	op := ""
	for _, prefix := range []string{">=", "<=", "^", "~", ">", "<", "="} {
		if strings.HasPrefix(field, prefix) {
			op = prefix
			field = strings.TrimSpace(strings.TrimPrefix(field, prefix))
			break
		}
	}
	ver, err := normalizeVersion(field)
	if err != nil {
		return versionTerm{}, fmt.Errorf("bad constraint %q: %v", field, err)
	}
	if op == "" {
		op = "="
	}
	return versionTerm{op: op, ver: ver}, nil
}

func (c parsedConstraint) matches(version string) bool {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if len(c.or) == 0 {
		return true
	}
	for _, branch := range c.or {
		ok := true
		for _, term := range branch.terms {
			if !term.matches(version) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (t versionTerm) matches(version string) bool {
	cmp := compareVersions(version, t.ver)
	switch t.op {
	case "*":
		return true
	case "=":
		return cmp == 0
	case ">=":
		return cmp >= 0
	case ">":
		return cmp > 0
	case "<=":
		return cmp <= 0
	case "<":
		return cmp < 0
	case "^":
		if cmp < 0 {
			return false
		}
		upper := caretUpper(t.ver)
		return compareVersions(version, upper) < 0
	case "~":
		if cmp < 0 {
			return false
		}
		upper := tildeUpper(t.ver)
		return compareVersions(version, upper) < 0
	}
	return false
}

func majorMinorPatch(ver string) (string, string, string) {
	parts := strings.Split(strings.TrimPrefix(ver, "v"), ".")
	for len(parts) < 3 {
		parts = append(parts, "0")
	}
	return parts[0], parts[1], parts[2]
}

func caretUpper(ver string) string {
	major, minor, patch := majorMinorPatch(ver)
	if major != "0" {
		return nextNumber(major) + ".0.0"
	}
	if minor != "0" {
		return "0." + nextNumber(minor) + ".0"
	}
	return "0.0." + nextNumber(patch)
}

func tildeUpper(ver string) string {
	major, minor, _ := majorMinorPatch(ver)
	return major + "." + nextNumber(minor) + ".0"
}

func nextNumber(s string) string {
	var n int
	_, _ = fmt.Sscanf(s, "%d", &n)
	return fmt.Sprintf("%d", n+1)
}
