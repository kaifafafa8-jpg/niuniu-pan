package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The acceptance list docs/cases.md: one subtest for each of its numbers. A file holds the cases of some chapters.
func TestCases(t *testing.T) {
	for name, play := range allCases(t) {
		t.Run(name, func(t *testing.T) { play(newScene(t)) })
	}
}

func allCases(t *testing.T) map[string]func(s *scene) {
	t.Helper()
	all := map[string]func(s *scene){}
	for _, chapter := range []map[string]func(s *scene){casesBeforeVerdict, casesFirstVerdict, casesOnline, casesAfter, casesTold, casesKinds, casesSold} {
		for name, play := range chapter {
			if all[name] != nil {
				t.Fatalf("case %s has two tests", name)
			}
			all[name] = play
		}
	}
	return all
}

// Every number of the list is played here, but for three that are of the desk's page alone: those are in web/backend/e2e; and
// for those that say themselves that they wait for payment to be connected. No test has a number that is not in the list.
func TestRule_EveryCaseTested(t *testing.T) {
	numbers := func(path, pattern string) (out []string) {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(string(text), -1) {
			out = append(out, m[1])
		}
		return out
	}
	list := numbers("../../docs/cases.md", `(?m)^\| (\d+\.\d+) \|`)
	if len(list) != 175 {
		t.Fatalf("read %d numbers in the list", len(list))
	}
	specs, err := filepath.Glob("../../web/backend/e2e/*.spec.ts")
	if err != nil || len(specs) == 0 {
		t.Fatalf("no specs: %v", err)
	}
	var onPages []string
	for _, path := range specs {
		onPages = append(onPages, numbers(path, "(?m)^\\s*test\\(['\"`](\\d+\\.\\d+) ")...)
	}
	unpaid := []string{"15.1", "15.2", "15.3", "15.4", "15.5", "15.6"}
	if text, err := os.ReadFile("../../docs/cases.md"); err != nil || !strings.Contains(string(text), "15.1 到 15.6 是下单，接通支付时测") {
		t.Errorf("the list does not say what waits for payment: %v", err)
	}
	played := slices.Collect(maps.Keys(allCases(t)))
	for _, name := range list {
		if slices.Contains(unpaid, name) {
			continue
		}
		where := played
		if slices.Contains([]string{"3.6", "3.7", "3.10"}, name) {
			where = onPages
		}
		if !slices.Contains(where, name) {
			t.Errorf("no test for %s", name)
		}
	}
	for _, name := range slices.Concat(played, onPages) {
		if !slices.Contains(list, name) {
			t.Errorf("%s is tested and not in the list", name)
		}
	}
}
