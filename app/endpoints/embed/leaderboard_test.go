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
