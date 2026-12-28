package dockerlint

import (
	"strings"
	"testing"
)

func TestReleaseAge(t *testing.T) {
	tests := []struct {
		name         string
		days         int
		src, wantFix string
	}{
		{"off by default", 0, "FROM node:22\nRUN npm install\n", ""},
		{"npm install", 7, "FROM node:22\nRUN npm install\n", "npm_config_min_release_age=7"},
		{"npm ci is pinned", 7, "FROM node:22\nRUN npm ci\n", ""},
		{"npm flag set", 7, "FROM node:22\nRUN npm install --min-release-age=7\n", ""},
		{"gate inherited by stage", 7, "FROM node:22 AS base\nENV npm_config_min_release_age=7\nFROM base\nRUN npm i x\n", ""},
		{"pnpm minutes", 2, "FROM node:22\nRUN pnpm add x\n", "minimumReleaseAge: 2880"},
		{"pnpm frozen", 2, "FROM node:22\nRUN pnpm install --frozen-lockfile\n", ""},
		{"uv pip", 3, "FROM python:3.13\nRUN apt-get update && uv pip install flask\n", `UV_EXCLUDE_NEWER="3 days"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, f := range Lint(tc.src, true, Options{MinReleaseAgeDays: tc.days}).Findings {
				if f.Rule == RuleReleaseAge {
					got = append(got, f.Message)
				}
			}
			if tc.wantFix == "" && len(got) != 0 {
				t.Fatalf("unexpected findings: %v", got)
			}
			if tc.wantFix != "" && (len(got) != 1 || !strings.Contains(got[0], tc.wantFix)) {
				t.Fatalf("findings = %v, want %q", got, tc.wantFix)
			}
		})
	}
}
