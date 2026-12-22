package config

import (
	"slices"
	"testing"

	"github.com/zoubingwu/ratash/internal/state"
)

func TestLegacyRuleOverrides(t *testing.T) {
	saved := []string{"X", "B", "Y", "C"}
	overrides := InferEdits([]byte("rules: [A, B, C]"), saved)
	if overrides == nil {
		t.Fatal("could not migrate legacy edits")
	}
	got, err := overlay([]string{"A", "D", "B", "E", "C"}, overrides.Edits)
	if err != nil || !slices.Equal(got, []string{"X", "D", "B", "E", "Y", "C"}) {
		t.Fatal(got, err)
	}
	if InferEdits([]byte("rules: [A, A]"), []string{"A"}) != nil {
		t.Fatal("ambiguous migration changed the saved list")
	}
}

func TestDependentRuleOverrides(t *testing.T) {
	edits := []state.RuleEdit{
		{Kind: "after", Target: "A", Rule: "X"},
		{Kind: "replace", Target: "X", Rule: "Y"},
		{Kind: "before", Target: "Y", Rule: "Z"},
		{Kind: "append", Rule: "B"},
	}
	for _, tc := range []struct{ base, want []string }{
		{[]string{"A", "B"}, []string{"A", "Z", "Y", "B"}},
		{[]string{"A", "A"}, []string{"A", "A", "B"}},
		{[]string{"C"}, []string{"C", "B"}},
	} {
		got, err := overlay(tc.base, edits)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Fatal(got, err)
		}
	}
}
