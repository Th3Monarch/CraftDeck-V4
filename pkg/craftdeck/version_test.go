// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeck

import (
	"runtime/debug"
	"testing"
)

func TestCoreVersionFromBuildInfo(t *testing.T) {
	const fallback = "4.2.1"

	cases := []struct {
		name string
		bi   *debug.BuildInfo
		want string
	}{
		{
			name: "nil build info",
			bi:   nil,
			want: fallback,
		},
		{
			name: "main module keeps Desktop fallback",
			bi: &debug.BuildInfo{
				Main: debug.Module{Path: coreModulePath, Version: "v4.2.2-core.1"},
			},
			want: fallback,
		},
		{
			name: "external consumer prerelease tag",
			bi: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/craftdeck-cli"},
				Deps: []*debug.Module{
					{Path: coreModulePath, Version: "v4.2.2-core.1"},
				},
			},
			want: "4.2.2-core.1",
		},
		{
			name: "external consumer stable tag",
			bi: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/craftdeck-cli"},
				Deps: []*debug.Module{
					{Path: coreModulePath, Version: "v4.3.0"},
				},
			},
			want: "4.3.0",
		},
		{
			name: "external consumer local replace falls back",
			bi: &debug.BuildInfo{
				Main: debug.Module{Path: "example.com/craftdeck-cli"},
				Deps: []*debug.Module{
					{
						Path:    coreModulePath,
						Version: "v4.2.1",
						Replace: &debug.Module{Path: "../CraftDeck-V4", Version: ""},
					},
				},
			},
			want: fallback,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := coreVersionFromBuildInfo(tc.bi, fallback); got != tc.want {
				t.Fatalf("coreVersionFromBuildInfo() = %q, want %q", got, tc.want)
			}
		})
	}
}
