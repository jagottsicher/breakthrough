package search

import (
	"reflect"
	"testing"
)

func TestGrepArgsKeywordUsesFixedString(t *testing.T) {
	got := GrepArgs("TODO", ModeKeyword, false, false, false)
	want := []string{"-n", "-I", "-i", "-F", "-e", "TODO"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GrepArgs keyword = %v, want %v", got, want)
	}
}

// TestGrepArgsGlobTreatedAsKeyword pins that Glob has no meaning for
// file content (see GrepArgs' own doc comment) — treated the same as
// Keyword, a fixed-string match.
func TestGrepArgsGlobTreatedAsKeyword(t *testing.T) {
	got := GrepArgs("TODO", ModeGlob, false, false, false)
	want := []string{"-n", "-I", "-i", "-F", "-e", "TODO"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GrepArgs glob = %v, want %v", got, want)
	}
}

func TestGrepArgsRegexUsesExtendedFlag(t *testing.T) {
	got := GrepArgs(`func \w+\(`, ModeRegex, false, false, false)
	want := []string{"-n", "-I", "-i", "-E", "-e", `func \w+\(`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GrepArgs regex = %v, want %v", got, want)
	}
}

// TestGrepArgsCaseSensitiveOmitsIFlag pins that caseSensitive drops -i
// — unlike find/locate, grep's own default (no -i) is already
// case-sensitive, so caseSensitive=false is what adds -i here (see
// GrepArgs' own doc comment on why that's now the default, matching
// find/locate, rather than leaving grep as the one case-sensitive-by-
// default outlier).
func TestGrepArgsCaseSensitiveOmitsIFlag(t *testing.T) {
	got := GrepArgs("TODO", ModeKeyword, true, false, false)
	want := []string{"-n", "-I", "-F", "-e", "TODO"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GrepArgs case-sensitive = %v, want %v", got, want)
	}
}

// TestGrepArgsWholeWordsAndFirstHit pins MC's own "Whole words"/"First
// hit" checkboxes: -w and -m 1, both real extensions confirmed present
// on every grep this app targets (see GrepArgs' own doc comment).
func TestGrepArgsWholeWordsAndFirstHit(t *testing.T) {
	got := GrepArgs("TODO", ModeKeyword, false, true, true)
	want := []string{"-n", "-I", "-i", "-w", "-m", "1", "-F", "-e", "TODO"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GrepArgs whole-words+first-hit = %v, want %v", got, want)
	}
}
