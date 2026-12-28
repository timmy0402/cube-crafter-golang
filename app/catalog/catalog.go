// Package catalog holds the OLL and PLL algorithms that /oll and /pll show,
// their groups, and the pictures of their cases (preload.go). It also holds the
// F2L algorithms, which only /train shows, with no groups and no pictures. The
// algorithms are compiled in; the pictures are read from storage at startup.
package catalog

import (
	"cmp"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// algorithmsJSON holds every case's moves: {"oll": {"1": "R U2 …"}, "pll": …}.
//
//go:embed algorithms.json
var algorithmsJSON []byte

// Set is a set of algorithms: OLL, PLL or F2L. The zero Set is none of them.
type Set int

const (
	OLL Set = iota + 1
	PLL
	F2L
)

// Sets are the sets with groups and pictures, which /oll and /pll show and
// Preload reads: OLL first.
var Sets = []Set{OLL, PLL}

// TrainerSets are the sets /train practices, in the order it offers them. They
// are every set there is.
var TrainerSets = []Set{PLL, OLL, F2L}

// Key is the set's key in custom IDs, storage keys and command names: "oll".
func (s Set) Key() string {
	switch s {
	case OLL:
		return "oll"
	case PLL:
		return "pll"
	case F2L:
		return "f2l"
	}
	return ""
}

// Name is the set's name as users read it: "OLL".
func (s Set) Name() string {
	return strings.ToUpper(s.Key())
}

// ParseSet returns the set with this key, one of TrainerSets.
func ParseSet(key string) (Set, bool) {
	for _, s := range TrainerSets {
		if s.Key() == key {
			return s, true
		}
	}
	return 0, false
}

// Case is one case of a set, such as OLL 21, and the moves that solve it.
type Case struct {
	ID    string // "21", "Aa"
	Moves string
}

// Group is a named group of cases, such as OLL's "Cross".
type Group struct {
	Slug  string // the name in lower case with dashes, for custom IDs: "big-lightning-bolt"
	Name  string
	Cases []Case
}

// groupCases lists each set's groups by name, with their cases in the order
// they are shown. OLL's "Knight Move Shape" and "Square Shape" are additions:
// without them OLL 5, 6 and 13-16 would be in no group, and no one could
// reach them.
var groupCases = map[Set]map[string][]string{
	OLL: {
		"Awkward Shape":        {"29", "30", "41", "42"},
		"Big Lightning Bolt":   {"39", "40"},
		"C Shape":              {"34", "46"},
		"Corners Oriented":     {"28", "57"},
		"Cross":                {"21", "22", "23", "24", "25", "26", "27"},
		"Dot":                  {"1", "2", "3", "4", "17", "18", "19", "20"},
		"Fish Shape":           {"9", "10", "35", "37"},
		"I Shape":              {"51", "52", "55", "56"},
		"Knight Move Shape":    {"13", "14", "15", "16"},
		"P Shape":              {"31", "32", "43", "44"},
		"Small L Shape":        {"47", "48", "49", "50", "53", "54"},
		"Small Lightning Bolt": {"7", "8", "11", "12"},
		"Square Shape":         {"5", "6"},
		"T Shape":              {"33", "45"},
		"W Shape":              {"36", "38"},
	},
	PLL: {
		"Adjacent Corner Swap": {"Aa", "Ab", "F", "Ga", "Gb", "Gc", "Gd", "Ja", "Jb", "Ra", "Rb", "T"},
		"Diagonal Corner Swap": {"E", "Na", "Nb", "V", "Y"},
		"Edges Only":           {"H", "Ua", "Ub", "Z"},
	},
}

// moves and groups are built once, from algorithmsJSON and groupCases.
var moves, groups = mustLoad()

// mustLoad reads the compiled-in data. It panics if the data is broken, which
// the tests would catch first.
func mustLoad() (map[Set]map[string]string, map[Set][]Group) {
	m, g, err := load(algorithmsJSON, groupCases)
	if err != nil {
		panic(err)
	}
	return m, g
}

// load parses the moves and builds each set's groups, sorted by name. It fails
// on a group case with no moves.
func load(data []byte, cases map[Set]map[string][]string) (map[Set]map[string]string, map[Set][]Group, error) {
	var byKey map[string]map[string]string
	if err := json.Unmarshal(data, &byKey); err != nil {
		return nil, nil, fmt.Errorf("catalog: algorithms.json: %w", err)
	}
	m := make(map[Set]map[string]string)
	g := make(map[Set][]Group)
	for _, s := range TrainerSets {
		m[s] = byKey[s.Key()]
		for name, ids := range cases[s] {
			grp := Group{Slug: strings.ReplaceAll(strings.ToLower(name), " ", "-"), Name: name}
			for _, id := range ids {
				mv, ok := m[s][id]
				if !ok {
					return nil, nil, fmt.Errorf("catalog: %s group %q: no moves for %s", s.Name(), name, id)
				}
				grp.Cases = append(grp.Cases, Case{ID: id, Moves: mv})
			}
			g[s] = append(g[s], grp)
		}
		slices.SortFunc(g[s], func(a, b Group) int { return strings.Compare(a.Name, b.Name) })
	}
	return m, g, nil
}

// Groups returns the set's groups, sorted by name. The caller must not change
// them.
func Groups(s Set) []Group {
	return groups[s]
}

// GroupBySlug returns the set's group with this slug.
func GroupBySlug(s Set, slug string) (Group, bool) {
	i := slices.IndexFunc(groups[s], func(g Group) bool { return g.Slug == slug })
	if i < 0 {
		return Group{}, false
	}
	return groups[s][i], true
}

// CaseIDs returns the IDs of the set's cases, in number order for OLL and F2L
// and in alphabetical order for PLL.
func CaseIDs(s Set) []string {
	return slices.SortedFunc(maps.Keys(moves[s]), func(a, b string) int {
		// A PLL ID isn't a number, so both are 0 and the letters decide.
		na, _ := strconv.Atoi(a)
		nb, _ := strconv.Atoi(b)
		return cmp.Or(cmp.Compare(na, nb), strings.Compare(a, b))
	})
}

// FindCase returns the set's case with this ID, whose case doesn't matter:
// "aa" finds PLL's Aa.
func FindCase(s Set, id string) (Case, bool) {
	for known, mv := range moves[s] {
		if strings.EqualFold(known, id) {
			return Case{ID: known, Moves: mv}, true
		}
	}
	return Case{}, false
}
