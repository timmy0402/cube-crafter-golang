package embed

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/challenge"
)

// Replies of /leaderboard.
const (
	// GuildOnly refuses /leaderboard outside a server, where there are no
	// members to rank.
	GuildOnly = "This command only works in a server."
	// NoDailySolvesToday answers /leaderboard when no member of the server has
	// done today's daily challenge.
	NoDailySolvesToday = "No daily solves found for today."
)

// maxFieldValue is the most characters an embed field's value may have.
const maxFieldValue = 1024

// levelsFooter explains the levels next to the names on a leaderboard.
const levelsFooter = "Levels come from each member's best 3x3 Ao12."

// Leaderboard is the /leaderboard embed: each member's name, with their level
// if they have one, and time, in the order given. Rows stop before either
// field would pass Discord's 1,024 characters, and the description then says
// how many were left out.
func Leaderboard(guildName string, standings []challenge.Standing) discord.EmbedRequest {
	var (
		names, times     []string
		nameLen, timeLen int
		footer           *discord.EmbedFooterRequest
	)
	for _, s := range standings {
		name, result := s.Username, attemptTime(s.Attempt)
		if s.Level != 0 {
			name += " · " + levelName(s.Level)
		}
		sep := 0 // the newline before every line but the first
		if len(names) > 0 {
			sep = 1
		}
		n, t := nameLen+sep+utf8.RuneCountInString(name), timeLen+sep+utf8.RuneCountInString(result)
		if n > maxFieldValue || t > maxFieldValue {
			break
		}
		names, times = append(names, name), append(times, result)
		nameLen, timeLen = n, t
		if s.Level != 0 {
			footer = &discord.EmbedFooterRequest{Text: levelsFooter}
		}
	}

	description := "Today's solve time leaderboard of the server"
	if more := len(standings) - len(names); more > 0 {
		description += fmt.Sprintf("\n…and %d more.", more)
	}
	return discord.EmbedRequest{
		Title:       fmt.Sprintf("%s's Daily Leaderboard", guildName),
		Description: description,
		Color:       ColorBlue,
		Fields: []discord.EmbedFieldRequest{
			{Name: "Name", Value: strings.Join(names, "\n"), Inline: true},
			{Name: "Time", Value: strings.Join(times, "\n"), Inline: true},
		},
		Footer: footer,
	}
}
