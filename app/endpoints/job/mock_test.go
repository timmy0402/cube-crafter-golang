package job

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
)

// fakeGateway has guilds servers and records every presence set.
type fakeGateway struct {
	guilds    int
	presences []gateway.PresenceRequest
}

func (f *fakeGateway) UpdatePresence(_ context.Context, p gateway.PresenceRequest) error {
	f.presences = append(f.presences, p)
	return nil
}

func (f *fakeGateway) GuildCount() int { return f.guilds }

// fakeTimers holds a fixed number of timers.
type fakeTimers int

func (f fakeTimers) Len() int { return int(f) }

// fakePoster records the server counts it posts.
type fakePoster struct{ posted []int }

func (f *fakePoster) PostStats(_ context.Context, guilds int) error {
	f.posted = append(f.posted, guilds)
	return nil
}

// fakeDMSender records the direct messages it sends.
type fakeDMSender struct {
	users    []int64
	messages []discord.MessageRequest
}

func (f *fakeDMSender) SendDM(_ context.Context, userID int64, m discord.MessageRequest) error {
	f.users = append(f.users, userID)
	f.messages = append(f.messages, m)
	return nil
}
