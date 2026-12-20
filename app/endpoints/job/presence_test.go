package job

import (
	"testing"

	"cubecrafter/app/adapter/discord/gateway"
)

// The status cycles through the three activities, first to last, then again.
func TestPresenceJobCycles(t *testing.T) {
	gw := &fakeGateway{guilds: 7}
	j := presenceJob(gw)
	for range 4 {
		if err := j.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	want := []gateway.ActivityRequest{
		{Type: gateway.ActivityWatching, Name: "/scramble for 7 servers"},
		// Discord shows "Competing in /daily": the name doesn't repeat the verb.
		{Type: gateway.ActivityCompeting, Name: "/daily"},
		{Type: gateway.ActivityWatching, Name: "Begging for review on https://top.gg/bot/1197268536918278236"},
		{Type: gateway.ActivityWatching, Name: "/scramble for 7 servers"},
	}
	if len(gw.presences) != len(want) {
		t.Fatalf("%d presences set, want %d", len(gw.presences), len(want))
	}
	for i, p := range gw.presences {
		if p.Status != gateway.StatusOnline || len(p.Activities) != 1 || p.Activities[0] != want[i] {
			t.Fatalf("presence %d = %+v, want online with %+v", i, p, want[i])
		}
	}
}
