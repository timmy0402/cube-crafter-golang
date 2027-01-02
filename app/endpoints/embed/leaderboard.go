package embed

import (
	"fmt"
	"unicode/utf8"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/challenge"
)

// Replies of /leaderboard.
const (
	// GuildOnly refuses /leaderboard outside a server, where there are no
	// members to rank, and /level_roles, which has no roles to manage there.
	GuildOnly = "This command only works in a server."
	// NoDailySolvesToday answers /leaderboard when no member of the server has
	// done today's daily challenge.
	NoDailySolvesToday = "No daily solves found for today."
)

// maxDescription is the most characters an embed's description may have.
const maxDescription = 4096

// levelsFooter explains the levels next to the names on a leaderboard.
const levelsFooter = "Levels come from each member's best 3x3 Ao12."

// Leaderboard is the /leaderboard embed: one line per member, in the order
// given (challenge.Rank's), with their place, their name, their level if they
// have one, and their time. Members with equal results share a place.
// Everything about a member is on one line, so a long name that wraps can't
// move a time next to someone else. Lines stop before the description would
// pass Discord's 4,096 characters, and its last line then says how many were
// left out.
func Leaderboard(guildName string, standings []challenge.Standing) discord.EmbedRequest {
	description := "Today's solve time leaderboard of the server\n"
	length := utf8.RuneCountInString(description)
	var footer *discord.EmbedFooterRequest
	places := challenge.Places(standings)
	for i, s := range standings {
		line := "\n" + leaderboardLine(places[i], s)
		length += utf8.RuneCountInString(line)
		// The line saying how many are left has to fit after this one too.
		if length+utf8.RuneCountInString(leaderboardRest(len(standings)-i-1)) > maxDescription {
			description += leaderboardRest(len(standings) - i)
			break
		}
		description += line
		if s.Level != 0 {
			footer = &discord.EmbedFooterRequest{Text: levelsFooter}
		}
	}
	return discord.EmbedRequest{
		Title:       fmt.Sprintf("%s's Daily Leaderboard", guildName),
		Description: description,
		Color:       ColorBlue,
		Footer:      footer,
	}
}

// leaderboardLine shows one member: "1. amy · Sub-20 · **11.00s**". The dot is
// escaped because Discord would otherwise make the lines a Markdown list and
// may number it itself: 1, 2, 3 where a tie makes it 1, 1, 3.
func leaderboardLine(place int, s challenge.Standing) string {
	name := s.Username
	if s.Level != 0 {
		name += " · " + levelName(s.Level)
	}
	return fmt.Sprintf(`%d\. %s · **%s**`, place, name, attemptTime(s.Attempt))
}

// leaderboardRest is the line that says how many members were left out, or ""
// when none were.
func leaderboardRest(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("\n…and %d more.", n)
}
