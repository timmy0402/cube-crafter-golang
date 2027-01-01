package embed

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/solve"
)

func TestLeaderboard(t *testing.T) {
	standings := []challenge.Standing{
		{Username: "amy", Attempt: solve.Attempt{Raw: cs(1100)}, Level: 12},
		{Username: "bob", Attempt: solve.Attempt{Raw: cs(900), Penalty: solve.PenaltyPlus2}}, // ties with amy
		{Username: "cat", Attempt: solve.Attempt{Raw: cs(950), Penalty: solve.PenaltyPlus2}},
		{Username: "dee", Attempt: solve.Attempt{Raw: cs(900), Penalty: solve.PenaltyDNF}, Level: 9},
	}
	got := Leaderboard("Cube Club", standings)
	want := discord.EmbedRequest{
		Title: "Cube Club's Daily Leaderboard",
		Description: "Today's solve time leaderboard of the server\n\n" +
			"1\\. amy · Sub-12 · **11.00s**\n" +
			"1\\. bob · **11.00s (+2)**\n" +
			"3\\. cat · **11.50s (+2)**\n" +
			"4\\. dee · Sub-9 · **9.00s (DNF)**",
		Color:  ColorBlue,
		Footer: &discord.EmbedFooterRequest{Text: "Levels come from each member's best 3x3 Ao12."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Leaderboard =\n%+v\nwant\n%+v", got, want)
	}
}

// The footer explains levels, so without any there is none.
func TestLeaderboardNoLevels(t *testing.T) {
	got := Leaderboard("Cube Club", []challenge.Standing{{Username: "amy", Attempt: solve.Attempt{Raw: cs(1100)}}})
	if got.Footer != nil {
		t.Errorf("footer = %+v, want none", got.Footer)
	}
}

// Lines stop before the description passes 4,096 characters, counting the
// line that says how many were left out. A list that ends exactly at 4,096 is
// shown whole.
func TestLeaderboardLimit(t *testing.T) {
	// The header is 45 characters with its newline. A line is a newline, the
	// place with "\. ", the name, " · " and a time such as "**10.01s**". Each
	// time is slower than the one before, so nobody shares a place.
	entry := func(place int, name string) challenge.Standing {
		return challenge.Standing{Username: name, Attempt: solve.Attempt{Raw: cs(int64(1000 + place))}}
	}
	lineLen := func(place, name int) int { return 1 + len(fmt.Sprint(place)) + 3 + name + 3 + 10 }

	var standings []challenge.Standing
	length := 45
	for place := 1; maxDescription-length >= 2*lineLen(100, 32); place++ {
		standings = append(standings, entry(place, strings.Repeat("a", 20)))
		length += lineLen(place, 20)
	}
	// Two more names that end the list exactly at the limit.
	n := len(standings)
	left := maxDescription - length - lineLen(n+1, 0) - lineLen(n+2, 0)
	standings = append(standings, entry(n+1, strings.Repeat("y", left/2)), entry(n+2, strings.Repeat("z", left-left/2)))

	whole := Leaderboard("Cube Club", standings).Description
	if got := utf8.RuneCountInString(whole); got != maxDescription {
		t.Errorf("a full list is %d characters, want exactly %d", got, maxDescription)
	}
	if strings.Contains(whole, "more.") {
		t.Errorf("a list that fits says some were left out: %q", whole[len(whole)-60:])
	}

	cut := Leaderboard("Cube Club", append(standings, entry(n+3, "one"), entry(n+4, "two"))).Description
	if got := utf8.RuneCountInString(cut); got > maxDescription {
		t.Errorf("a list cut short is %d characters, want at most %d", got, maxDescription)
	}
	// The last of the exact list makes room for the line about the rest.
	shown := strings.Count(cut, "s**")
	if want := fmt.Sprintf("\n…and %d more.", len(standings)+2-shown); shown != len(standings)-1 || !strings.HasSuffix(cut, want) {
		t.Errorf("%d members shown, ending %q; want %d and %q", shown, cut[len(cut)-40:], len(standings)-1, want)
	}
}
