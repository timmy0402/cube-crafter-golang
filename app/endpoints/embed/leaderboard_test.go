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
		{Username: "amy", Attempt: solve.Attempt{Raw: cs(1100)}},
		{Username: "cat", Attempt: solve.Attempt{Raw: cs(950), Penalty: solve.PenaltyPlus2}},
		{Username: "dee", Attempt: solve.Attempt{Raw: cs(900), Penalty: solve.PenaltyDNF}},
	}
	got := Leaderboard("Cube Club", standings)
	want := discord.EmbedRequest{
		Title:       "Cube Club's Daily Leaderboard",
		Description: "Today's solve time leaderboard of the server",
		Color:       ColorBlue,
		Fields: []discord.EmbedFieldRequest{
			{Name: "Name", Value: "amy\ncat\ndee", Inline: true},
			{Name: "Time", Value: "11.00s\n11.50s (+2)\n9.00s (DNF)", Inline: true},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Leaderboard =\n%+v\nwant\n%+v", got, want)
	}
}

// A member's level follows their name, and a footer says where levels come
// from.
func TestLeaderboardLevels(t *testing.T) {
	got := Leaderboard("Cube Club", []challenge.Standing{
		{Username: "amy", Attempt: solve.Attempt{Raw: cs(1100)}, Level: 12},
		{Username: "cat", Attempt: solve.Attempt{Raw: cs(1200)}},
	})
	if want := "amy · Sub-12\ncat"; got.Fields[0].Value != want {
		t.Errorf("Name field = %q, want %q", got.Fields[0].Value, want)
	}
	if want := "11.00s\n12.00s"; got.Fields[1].Value != want {
		t.Errorf("Time field = %q, want %q", got.Fields[1].Value, want)
	}
	if got.Footer == nil || got.Footer.Text != "Levels come from each member's best 3x3 Ao12." {
		t.Errorf("footer = %+v, want where levels come from", got.Footer)
	}
}

// The levels count toward the field's 1,024 characters.
func TestLeaderboardFieldLimitWithLevels(t *testing.T) {
	var standings []challenge.Standing
	for i := range 40 {
		// 22 characters and " · Sub-20" make 31, 32 with the newline.
		standings = append(standings, challenge.Standing{Username: fmt.Sprintf("%022d", i), Attempt: solve.Attempt{Raw: cs(1000)}, Level: 20})
	}
	got := Leaderboard("Cube Club", standings)
	// 32 rows are 32 x 31 characters and 31 newlines: 1,023.
	if n := utf8.RuneCountInString(got.Fields[0].Value); n != 1023 {
		t.Errorf("Name field is %d characters, want 1,023", n)
	}
	if want := "Today's solve time leaderboard of the server\n…and 8 more."; got.Description != want {
		t.Errorf("Description = %q, want %q", got.Description, want)
	}
}

// Rows stop before a field passes 1,024 characters. A row that ends exactly at
// 1,024 is kept, and the description counts the rows left out.
func TestLeaderboardFieldLimit(t *testing.T) {
	var standings []challenge.Standing
	add := func(name string) {
		standings = append(standings, challenge.Standing{Username: name, Attempt: solve.Attempt{Raw: cs(1000)}})
	}
	// 31 names of 31 characters and one of 32, with 31 newlines: 1,024.
	for i := range 31 {
		add(fmt.Sprintf("%031d", i))
	}
	add(strings.Repeat("z", 32))
	add("x") // one more character would pass the limit
	add("y")

	got := Leaderboard("Cube Club", standings)
	names := got.Fields[0].Value
	if n := utf8.RuneCountInString(names); n != maxFieldValue {
		t.Errorf("Name field is %d characters, want exactly %d", n, maxFieldValue)
	}
	if rows := strings.Count(names, "\n") + 1; rows != 32 {
		t.Errorf("Name field has %d rows, want 32", rows)
	}
	if rows := strings.Count(got.Fields[1].Value, "\n") + 1; rows != 32 {
		t.Errorf("Time field has %d rows, want 32 like the names", rows)
	}
	if want := "Today's solve time leaderboard of the server\n…and 2 more."; got.Description != want {
		t.Errorf("Description = %q, want %q", got.Description, want)
	}
}
