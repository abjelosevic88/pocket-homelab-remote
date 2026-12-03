package server

import (
	"strings"
	"testing"
)

func TestTerminalColors(t *testing.T) {
	s := terminalColors("")
	for _, want := range []string{"foreground: rgb:cc/cc/cc", "background: rgb:00/00/00", "color1: rgb:cd/31/31", "color15: rgb:ff/ff/ff"} {
		if !strings.Contains(s, want) {
			t.Fatalf("default scheme %q lacks %q", s, want)
		}
	}
	if s := terminalColors("black-white"); !strings.Contains(s, "background: rgb:ff/ff/ff") {
		t.Fatalf("black-white: %q", s)
	}
	if got := terminalColors("foreground: rgb:ff/00/00"); got != "foreground: rgb:ff/00/00" {
		t.Fatalf("custom scheme changed: %q", got)
	}
	if n := strings.Count(terminalColors("gray-black"), ";"); n != 17 {
		t.Fatalf("want 18 pairs, got %d separators", n+1)
	}
}
