package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestDesktopEntryPoint(t *testing.T) {
	var stderr bytes.Buffer
	launched := false
	code := run(nil, &stderr, func(version string) error {
		launched = true
		if version != appVersion {
			t.Fatalf("version=%q, want %q", version, appVersion)
		}
		return nil
	})
	if code != 0 || !launched || stderr.Len() != 0 {
		t.Fatalf("code=%d launched=%t stderr=%q", code, launched, stderr.String())
	}
}

func TestRetiredCLIArgumentsDoNotLaunchDesktop(t *testing.T) {
	for _, command := range []string{"list", "inspect", "replay", "watch", "--help"} {
		t.Run(command, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run([]string{command}, &stderr, func(string) error {
				t.Fatal("retired command launched a window")
				return nil
			})
			if code != 2 || !strings.Contains(stderr.String(), "CLI commands have been retired") {
				t.Fatalf("code=%d stderr=%q", code, stderr.String())
			}
		})
	}
}

func TestDesktopLaunchFailure(t *testing.T) {
	var stderr bytes.Buffer
	if code := run(nil, &stderr, func(string) error { return errors.New("synthetic launch failure") }); code != 1 || !strings.Contains(stderr.String(), "synthetic launch failure") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}
