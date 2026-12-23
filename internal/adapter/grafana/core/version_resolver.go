package core

import (
	"log/slog"

	"github.com/esnet/gdg/internal/domain"
)

// ResolveAPIVersion returns the best server-served version for the given manifest version.
// It calls DiscoverAPIGroup to get the full list of served versions, then uses
// BestServedVersion to pick the closest match. On discovery failure it falls back
// to desc.FallbackVersion and logs a warning.
//
// The manifestVersion is the raw "group/version" string stored in GdgApiVersion —
// only the version component (after the last "/") is used for matching.
func (b *Service) ResolveAPIVersion(desc domain.ResourceDescriptor, manifestVersion string) string {
	// Extract only the version component from "group/version" strings.
	version := versionComponent(manifestVersion)

	info, err := b.DiscoverAPIGroup(desc.Group)
	if err != nil {
		slog.Warn("ResolveAPIVersion: discovery failed, using fallback",
			"group", desc.Group,
			"fallback", desc.FallbackVersion,
			"err", err,
		)
		return desc.FallbackVersion
	}

	resolved := BestServedVersion(info.ServedVersions, info.PreferredVersion, version)

	if version != "" && resolved != version {
		slog.Warn("ResolveAPIVersion: manifest version not served, using closest match",
			"group", desc.Group,
			"manifestVersion", version,
			"resolvedVersion", resolved,
		)
	}

	return resolved
}

// versionComponent extracts the version part from a "group/version" string.
// If there is no slash, the input is returned as-is (already a bare version).
// If the input contains more than one slash it is not a valid group/version
// string; an empty string is returned so callers fall back to the preferred
// server version.
func versionComponent(apiVersion string) string {
	slash := -1
	for i, c := range apiVersion {
		if c == '/' {
			if slash != -1 {
				// More than one slash — malformed input.
				return ""
			}
			slash = i
		}
	}
	if slash == -1 {
		return apiVersion
	}
	return apiVersion[slash+1:]
}
