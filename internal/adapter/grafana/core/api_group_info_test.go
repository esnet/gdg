package core

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKubeMajor(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"v1", 1},
		{"v2", 2},
		{"v1beta1", 1},
		{"v1beta2", 1},
		{"v1alpha1", 1},
		{"v1alpha2", 1},
		{"v1rc1", 1},
		{"v2alpha3", 2},
		{"garbage", 0},
		{"", 0},
		{"v", 0},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := kubeMajor(tt.input)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestBestServedVersion(t *testing.T) {
	tests := []struct {
		name            string
		served          []string
		preferred       string
		manifestVersion string
		want            string
	}{
		{
			name:            "exact match",
			served:          []string{"v1beta1", "v1"},
			preferred:       "v1",
			manifestVersion: "v1beta1",
			want:            "v1beta1",
		},
		{
			name:            "empty manifest uses preferred",
			served:          []string{"v1beta1", "v1"},
			preferred:       "v1",
			manifestVersion: "",
			want:            "v1",
		},
		{
			name:            "gone same major picks highest stability GA over beta",
			served:          []string{"v1beta1", "v1"},
			preferred:       "v1",
			manifestVersion: "v1alpha1",
			want:            "v1",
		},
		{
			name:            "gone same major picks highest beta when no GA",
			served:          []string{"v1beta1", "v1beta2"},
			preferred:       "v1beta2",
			manifestVersion: "v1alpha1",
			want:            "v1beta2",
		},
		{
			name:            "gone no same-major match falls back to preferred",
			served:          []string{"v1"},
			preferred:       "v1",
			manifestVersion: "v2alpha1",
			want:            "v1",
		},
		{
			name:            "single version served exact match",
			served:          []string{"v1beta1"},
			preferred:       "v1beta1",
			manifestVersion: "v1beta1",
			want:            "v1beta1",
		},
		{
			name:            "unparseable manifest version falls back to preferred",
			served:          []string{"v1"},
			preferred:       "v1",
			manifestVersion: "garbage",
			want:            "v1",
		},
		{
			name:            "empty served list falls back to preferred",
			served:          []string{},
			preferred:       "v1",
			manifestVersion: "v1beta1",
			want:            "v1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BestServedVersion(tt.served, tt.preferred, tt.manifestVersion)
			require.Equal(t, tt.want, got)
		})
	}
}
