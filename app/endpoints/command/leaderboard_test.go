package command

import (
	"errors"
	"testing"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// The leaderboard comes after a deferral, as one public embed.
func TestLeaderboard(t *testing.T) {
	uc := &fakeLeaderboard{res: usecase.LeaderboardResult{
		GuildName: "Cube Club",
		Standings: []challenge.Standing{{Username: "amy", Attempt: solve.Attempt{Raw: 1100 * solve.Centisecond}}},
	}}
	rr := route(t, leaderboard(uc), `[]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	e := wantEmbed(t, &msg)
	if e.Title != "Cube Club's Daily Leaderboard" || len(e.Fields) != 2 || e.Fields[0].Value != "amy" || e.Fields[1].Value != "11.00s" {
		t.Errorf("embed = %+v, want Cube Club's leaderboard with amy's 11.00s", e)
	}
	if uc.gotGuild != testGuildID {
		t.Errorf("asked for guild %d, want %d", uc.gotGuild, testGuildID)
	}
}

// Nobody having entered today is answered after the deferral, so everyone
// sees it.
func TestLeaderboardNoEntries(t *testing.T) {
	rr := route(t, leaderboard(&fakeLeaderboard{res: usecase.LeaderboardResult{GuildName: "Cube Club"}}), `[]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	wantText(t, &msg, embed.NoDailySolvesToday, false)
}

// In a DM there are no members: refused before any deferral, so only the user
// sees it, and the use case doesn't run.
func TestLeaderboardInDM(t *testing.T) {
	uc := &fakeLeaderboard{}
	rr := routeDM(t, leaderboard(uc))

	rr.wantCalls(t, "callback 4")
	wantText(t, rr.callbacks[0].Data, embed.GuildOnly, true)
	if uc.calls != 0 {
		t.Errorf("the use case ran %d times, want 0", uc.calls)
	}
}

// A failure after the deferral gets the router's error reply, public like
// everything after a deferral.
func TestLeaderboardFails(t *testing.T) {
	uc := &fakeLeaderboard{err: errors.New("discord: GET /guilds/{guild}/members: 403 Forbidden")}
	rr := route(t, leaderboard(uc), `[]`)

	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	wantText(t, &msg, embed.CommandFailed, false)
}
