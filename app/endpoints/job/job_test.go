package job

import (
	"log/slog"
	"slices"
	"testing"
)

// A bot list gets a job only when it has a poster.
func TestAllBotListJobs(t *testing.T) {
	tests := []struct {
		name      string
		topgg     StatsPoster
		botlist   StatsPoster
		wantNames []string
	}{
		{"no posters", nil, nil, []string{"daily-scramble", "reminders", "presence", "runtime"}},
		{"Top.gg only", &fakePoster{}, nil, []string{"daily-scramble", "reminders", "presence", "runtime", "topgg"}},
		{"both", &fakePoster{}, &fakePoster{}, []string{"daily-scramble", "reminders", "presence", "runtime", "topgg", "botlist"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jobs := All(Deps{Gateway: &fakeGateway{}, TopGG: tt.topgg, BotList: tt.botlist, Log: slog.New(slog.DiscardHandler)})

			var names []string
			for _, j := range jobs {
				names = append(names, j.Name)
			}
			if !slices.Equal(names, tt.wantNames) {
				t.Fatalf("jobs = %v, want %v", names, tt.wantNames)
			}
		})
	}
}

// The posted count is the gateway's.
func TestStatsJobPostsGuildCount(t *testing.T) {
	poster := &fakePoster{}
	j := statsJob("topgg", poster, &fakeGateway{guilds: 42}, slog.New(slog.DiscardHandler))
	if err := j.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(poster.posted, []int{42}) {
		t.Fatalf("posted %v, want [42]", poster.posted)
	}
}
