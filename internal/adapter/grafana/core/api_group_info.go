package core

import (
	"sort"
	"strconv"

	k8sversion "k8s.io/apimachinery/pkg/version"
)

// APIGroupInfo holds the version information for a single Kubernetes API group
// as reported by the Grafana App Platform discovery endpoint (GET /apis).
type APIGroupInfo struct {
	// PreferredVersion is the server's preferred (usually storage) version.
	PreferredVersion string
	// ServedVersions lists every version the server currently serves for the group.
	ServedVersions []string
}

// kubeMajor extracts the major version number from a Kubernetes API version
// string (e.g. "v1beta2" → 1, "v2" → 2). Returns 0 for unparseable input.
// Only the leading numeric component is extracted; the qualifier (alpha/beta/rc)
// and qualifier number are intentionally ignored — they are handled by
// k8s.io/apimachinery's CompareKubeAwareVersionStrings.
func kubeMajor(v string) int {
	if len(v) < 2 || v[0] != 'v' {
		return 0
	}
	rest := v[1:]
	// Find where the digits end (before any alpha/beta/rc suffix).
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}
	return n
}

// BestServedVersion picks the most appropriate server-served version given the
// version recorded in a manifest file. Rules applied in order:
//
//  1. manifestVersion is empty → return preferred (legacy file, no preference).
//  2. manifestVersion is in served → return it exactly (happy path).
//  3. Find all served versions with the same major; sort by Kubernetes version
//     precedence (GA > beta > alpha, then by minor number descending) using
//     k8s.io/apimachinery/pkg/version.CompareKubeAwareVersionStrings; return
//     the highest. If none → return preferred.
//
// A warning is emitted by the caller (ResolveAPIVersion) when rule 3 fires.
func BestServedVersion(served []string, preferred, manifestVersion string) string {
	if manifestVersion == "" {
		return preferred
	}

	// Rule 2: exact match.
	for _, v := range served {
		if v == manifestVersion {
			return v
		}
	}

	// Rule 3: same-major fallback, sorted by K8s version precedence.
	wantMajor := kubeMajor(manifestVersion)
	if wantMajor == 0 {
		return preferred
	}

	var candidates []string
	for _, v := range served {
		if kubeMajor(v) == wantMajor {
			candidates = append(candidates, v)
		}
	}
	if len(candidates) == 0 {
		return preferred
	}

	// Sort descending: CompareKubeAwareVersionStrings(a, b) > 0 means a > b.
	sort.Slice(candidates, func(i, j int) bool {
		return k8sversion.CompareKubeAwareVersionStrings(candidates[i], candidates[j]) > 0
	})
	return candidates[0]
}
