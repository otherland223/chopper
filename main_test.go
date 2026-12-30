package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// @relation(R-AGENT-2, scope=line)
func TestSkillUsesCommandsThatExist(t *testing.T) {
	for _, m := range regexp.MustCompile("chopper ([a-z]+)[^`\n]*").FindAllStringSubmatch(skill, -1) {
		if !strings.Contains(usage, "\n  chopper "+m[1]) {
			t.Errorf("the skill names %q, which does not exist", m[0])
		}
		for _, option := range regexp.MustCompile(`--[a-z-]+`).FindAllString(m[0], -1) {
			if !strings.Contains(usage, option) {
				t.Errorf("the skill names %s, which does not exist", option)
			}
		}
	}
}

// @relation(R-SAFE-3, scope=line)
func TestCleanStopsTerminalCodes(t *testing.T) {
	if got := clean("a\x1b]0;x\x07b\n\tc\u009b"); got != "a]0;xb\n\tc" {
		t.Errorf("%q", got)
	}
}

// @relation(R-UI-3, scope=line)
func TestParseNumbers(t *testing.T) {
	got, err := parseNumbers("3, 5-7")
	if err != nil || !reflect.DeepEqual(got, []int{3, 5, 6, 7}) {
		t.Errorf("%v %v", got, err)
	}
	for _, s := range []string{"x", "7-5", "1-", "-3"} {
		if _, err := parseNumbers(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}
