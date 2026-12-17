package main

import (
	"io"
	"strings"
	"testing"
)

func TestPackageRequiresExplicitFreshOutput(t *testing.T) {
	for _, args := range [][]string{nil, {"extra"}, {"-unknown"}} {
		if err := command(args, io.Discard, io.Discard); err == nil {
			t.Fatal("accepted invalid package arguments", args)
		}
	}
}

func TestPreviewSigningIdentity(t *testing.T) {
	fingerprint := strings.Repeat("AB", 20)
	for _, tc := range []struct {
		name, requested string
		e2e             bool
		want            string
		invalid         bool
	}{
		{name: "normal app", want: "Apple Development:"},
		{name: "specific developer", requested: fingerprint, want: fingerprint},
		{name: "explicit temporary build", requested: "-"},
		{name: "automation", e2e: true},
		{name: "automation cannot use app identity", requested: fingerprint, e2e: true, invalid: true},
		{name: "incomplete fingerprint", requested: fingerprint[:38], invalid: true},
		{name: "malformed fingerprint", requested: strings.Repeat("x", 40), invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := signingIdentity(tc.requested, tc.e2e)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("identity = %q, error = %v", got, err)
			}
		})
	}
}
