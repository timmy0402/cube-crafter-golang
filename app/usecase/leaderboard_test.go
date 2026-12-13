package usecase

import (
	"errors"
	"slices"
	"testing"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/solve"
)

// pacific is UTC-8, a zone where the evening is already the next UTC day.
var pacific = time.FixedZone("PST", -8*60*60)

// eveningInPacific is 20:00 on Dec 13 in UTC-8: 04:00 on Dec 14 UTC.
var eveningInPacific = time.Date(2026, 12, 13, 20, 0, 0, 0, pacific)

func fixedClock(t time.Time) Clock {
	return ClockFunc(func() time.Time { return t })
}

func newClub() *fakeMemberSource {
	return &fakeMemberSource{guild: Guild{Name: "Cube Club", MemberIDs: []int64{10, 20, 30}}}
}

// The entries come back ranked, for the server's members, on today's UTC date.
func TestLeaderboard(t *testing.T) {
	members := newClub()
	challenges := &fakeChallenges{standings: []challenge.Standing{
		{Username: "dee", Attempt: solve.Attempt{Raw: secs(9), Penalty: solve.PenaltyDNF}},
		{Username: "bob", Attempt: solve.Attempt{Raw: secs(12)}},
		{Username: "cat", Attempt: solve.Attempt{Raw: secs(9.5), Penalty: solve.PenaltyPlus2}}, // counts as 11.50
		{Username: "amy", Attempt: solve.Attempt{Raw: secs(11)}},
	}}

	res, err := NewLeaderboard(members, challenges, fixedClock(eveningInPacific)).Execute(t.Context(), 300)
	if err != nil {
		t.Fatal(err)
	}
	if res.GuildName != "Cube Club" {
		t.Errorf("GuildName = %q, want Cube Club", res.GuildName)
	}
	var order []string
	for _, s := range res.Standings {
		order = append(order, s.Username)
	}
	if want := []string{"amy", "cat", "bob", "dee"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	if members.gotGuild != 300 {
		t.Errorf("asked for the members of guild %d, want 300", members.gotGuild)
	}
	if !slices.Equal(challenges.gotIDs, []int64{10, 20, 30}) {
		t.Errorf("queried member IDs %v, want the server's", challenges.gotIDs)
	}
	if want := (civil.Date{Year: 2026, Month: time.December, Day: 14}); challenges.gotDay != want {
		t.Errorf("queried day %v, want the UTC date %v", challenges.gotDay, want)
	}
}

func TestLeaderboardNoEntries(t *testing.T) {
	res, err := NewLeaderboard(newClub(), &fakeChallenges{}, fixedClock(eveningInPacific)).Execute(t.Context(), 300)
	if err != nil {
		t.Fatal(err)
	}
	if res.GuildName != "Cube Club" || len(res.Standings) != 0 {
		t.Errorf("result = %+v, want Cube Club with no standings", res)
	}
}

// Without the member list there is nothing to query.
func TestLeaderboardMembersFail(t *testing.T) {
	down := errors.New("discord: GET /guilds/{guild}/members: 403 Forbidden")
	challenges := &fakeChallenges{}
	_, err := NewLeaderboard(&fakeMemberSource{err: down}, challenges, fixedClock(eveningInPacific)).Execute(t.Context(), 300)
	if !errors.Is(err, down) {
		t.Fatalf("err = %v, want the member source's error", err)
	}
	if challenges.calls != 0 {
		t.Errorf("queried the leaderboard %d times, want 0", challenges.calls)
	}
}

func TestLeaderboardQueryFails(t *testing.T) {
	broken := errors.New("postgres: leaderboard: connection reset")
	_, err := NewLeaderboard(newClub(), &fakeChallenges{err: broken}, fixedClock(eveningInPacific)).Execute(t.Context(), 300)
	if !errors.Is(err, broken) {
		t.Fatalf("err = %v, want the query's error", err)
	}
}
