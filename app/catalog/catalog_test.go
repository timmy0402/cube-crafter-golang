package catalog

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestCaseCounts(t *testing.T) {
	if n := len(moves[OLL]); n != 57 {
		t.Errorf("algorithms.json has %d OLL cases, want 57", n)
	}
	if n := len(moves[PLL]); n != 21 {
		t.Errorf("algorithms.json has %d PLL cases, want 21", n)
	}
}

// Every case is in exactly one group, so every case can be reached. Before
// "Knight Move Shape" and "Square Shape" were added, OLL 5, 6 and 13-16 were
// in none.
func TestEveryCaseInOneGroup(t *testing.T) {
	for _, s := range Sets {
		seen := make(map[string]string)
		for _, g := range Groups(s) {
			for _, c := range g.Cases {
				if other, dup := seen[c.ID]; dup {
					t.Errorf("%s %s is in %q and %q", s.Name(), c.ID, other, g.Name)
				}
				seen[c.ID] = g.Name
				if c.Moves == "" || c.Moves != moves[s][c.ID] {
					t.Errorf("%s %s has moves %q, want algorithms.json's", s.Name(), c.ID, c.Moves)
				}
			}
		}
		for _, id := range slices.Sorted(maps.Keys(moves[s])) {
			if _, ok := seen[id]; !ok {
				t.Errorf("%s %s is in no group", s.Name(), id)
			}
		}
	}
}

func TestGroups(t *testing.T) {
	tests := []struct {
		set  Set
		want []string
	}{
		{OLL, []string{
			"Awkward Shape", "Big Lightning Bolt", "C Shape", "Corners Oriented", "Cross",
			"Dot", "Fish Shape", "I Shape", "Knight Move Shape", "P Shape", "Small L Shape",
			"Small Lightning Bolt", "Square Shape", "T Shape", "W Shape",
		}},
		{PLL, []string{"Adjacent Corner Swap", "Diagonal Corner Swap", "Edges Only"}},
	}
	for _, tt := range tests {
		t.Run(tt.set.Name(), func(t *testing.T) {
			var names []string
			slugs := make(map[string]bool)
			for _, g := range Groups(tt.set) {
				names = append(names, g.Name)
				if slugs[g.Slug] {
					t.Errorf("slug %q used twice", g.Slug)
				}
				slugs[g.Slug] = true
				// A slug is one part of a custom ID: no slash, no space.
				if g.Slug == "" || strings.ContainsAny(g.Slug, "/ ") || g.Slug != strings.ToLower(g.Slug) {
					t.Errorf("group %q has slug %q", g.Name, g.Slug)
				}
				if got, ok := GroupBySlug(tt.set, g.Slug); !ok || got.Name != g.Name {
					t.Errorf("GroupBySlug(%q) = %q, %v", g.Slug, got.Name, ok)
				}
			}
			if !slices.Equal(names, tt.want) {
				t.Errorf("groups = %q, want %q", names, tt.want)
			}
		})
	}
	if _, ok := GroupBySlug(OLL, "edges-only"); ok {
		t.Error("GroupBySlug found a PLL group among OLL's")
	}
}

// A group keeps its cases in the order they are listed.
func TestGroupCaseOrder(t *testing.T) {
	g, ok := GroupBySlug(OLL, "dot")
	if !ok {
		t.Fatal("no Dot group")
	}
	var ids []string
	for _, c := range g.Cases {
		ids = append(ids, c.ID)
	}
	if want := []string{"1", "2", "3", "4", "17", "18", "19", "20"}; !slices.Equal(ids, want) {
		t.Errorf("Dot cases = %q, want %q", ids, want)
	}
}

func TestLoadRefusesBrokenData(t *testing.T) {
	tests := []struct {
		name  string
		data  string
		cases map[Set]map[string][]string
	}{
		{"not JSON", `{`, nil},
		{"a case with no moves", `{"oll": {"1": "R U R'"}, "pll": {}}`, map[Set]map[string][]string{OLL: {"Dot": {"1", "2"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := load([]byte(tt.data), tt.cases); err == nil {
				t.Error("load succeeded, want an error")
			}
		})
	}
}

func TestParseSet(t *testing.T) {
	for _, s := range Sets {
		if got, ok := ParseSet(s.Key()); !ok || got != s {
			t.Errorf("ParseSet(%q) = %v, %v", s.Key(), got, ok)
		}
	}
	if _, ok := ParseSet("zbll"); ok {
		t.Error(`ParseSet("zbll") succeeded`)
	}
	if OLL.Name() != "OLL" || PLL.Key() != "pll" {
		t.Errorf("names: %q %q", OLL.Name(), PLL.Key())
	}
}
