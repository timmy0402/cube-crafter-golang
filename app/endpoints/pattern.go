package endpoints

import (
	"fmt"
	"strings"
)

// componentRoute is one route of Router.Component.
type componentRoute struct {
	pattern string
	parts   []patternPart
	h       Handler
}

// patternPart is one part of a pattern, between slashes: a literal, or a
// name that matches one part of the custom ID, or, last, the rest of it.
type patternPart struct {
	literal string
	name    string // set for {name} and {name...}
	rest    bool   // {name...}
}

// parsePattern splits a component pattern into its parts. It fails on an empty
// part, a brace that doesn't enclose a whole part, an empty or repeated name,
// or a {name...} that isn't last.
func parsePattern(pattern string) ([]patternPart, error) {
	fail := func(why string) error {
		return fmt.Errorf("endpoints: component pattern %q: %s", pattern, why)
	}
	segs := strings.Split(pattern, "/")
	parts := make([]patternPart, 0, len(segs))
	seen := make(map[string]bool)
	for i, s := range segs {
		inner, isName := strings.CutPrefix(s, "{")
		if isName {
			var closed bool
			if inner, closed = strings.CutSuffix(inner, "}"); !closed {
				return nil, fail("a part starting with { must end with }")
			}
		}
		switch {
		case s == "":
			return nil, fail("empty part")
		case !isName && strings.ContainsAny(s, "{}"):
			return nil, fail("a brace inside a literal part")
		case !isName:
			parts = append(parts, patternPart{literal: s})
			continue
		}
		name, rest := strings.CutSuffix(inner, "...")
		switch {
		case name == "" || strings.ContainsAny(name, "{}"):
			return nil, fail("bad name " + s)
		case seen[name]:
			return nil, fail("name " + name + " used twice")
		case rest && i != len(segs)-1:
			return nil, fail("{" + name + "...} must be the last part")
		}
		seen[name] = true
		parts = append(parts, patternPart{name: name, rest: rest})
	}
	return parts, nil
}

// match reports whether id matches the route's pattern, and returns what each
// name matched.
func (c componentRoute) match(id string) (map[string]string, bool) {
	var values map[string]string
	set := func(name, v string) {
		if values == nil {
			values = make(map[string]string)
		}
		values[name] = v
	}
	remaining := id
	for i, p := range c.parts {
		if p.rest {
			if remaining == "" {
				return nil, false
			}
			set(p.name, remaining)
			return values, true
		}
		part, after, more := strings.Cut(remaining, "/")
		// Every part but the last must be followed by a slash, and the last
		// must end the ID.
		if last := i == len(c.parts)-1; more == last {
			return nil, false
		}
		switch {
		case p.name == "" && part != p.literal:
			return nil, false
		case p.name != "" && part == "":
			return nil, false
		case p.name != "":
			set(p.name, part)
		}
		remaining = after
	}
	return values, true
}
