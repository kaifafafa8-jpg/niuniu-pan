package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	for _, chapter := range []map[string]func(s *scene){casesBeforeVerdict, casesFirstVerdict, casesOnline, casesAfter, casesTold} {
		for name, play := range chapter {
			if all[name] != nil {
				t.Fatalf("case %s has two tests", name)
			}
			all[name] = play
		}
	}
	return all
}

// Every number of the list has a test here or, for what only a page does, in web/backend/e2e; and no test has a number that
// is not in the list.
func TestRule_EveryCaseTested(t *testing.T) {
	list, err := os.ReadFile("../../docs/cases.md")
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\| (\d+\.\d+) \|`).FindAllStringSubmatch(string(list), -1) {
		missing[m[1]] = true
	}
	if len(missing) != 132 {
		t.Fatalf("read %d numbers in the list", len(missing))
	}
	tested := map[string]bool{}
	for name := range allCases(t) {
		tested[name] = true
	}
	specs, err := filepath.Glob("../../web/backend/e2e/*.spec.ts")
	if err != nil || len(specs) == 0 {
		t.Fatalf("no specs: %v", err)
	}
	for _, path := range specs {
		spec, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("(?m)^\\s*test\\(['\"`](\\d+\\.\\d+) ").FindAllStringSubmatch(string(spec), -1) {
			tested[m[1]] = true
		}
	}
	for name := range tested {
		if !missing[name] {
			t.Errorf("%s is tested and not in the list", name)
		}
		delete(missing, name)
	}
	if len(missing) > 0 {
		t.Errorf("no test for %v", slices.Sorted(maps.Keys(missing)))
	}
}
