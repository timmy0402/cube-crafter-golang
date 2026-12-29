package component

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// buttons returns the buttons of a message's single row.
func buttons(t *testing.T, components []discord.ComponentRequest) []discord.ButtonRequest {
	t.Helper()
	if len(components) != 1 {
		t.Fatalf("%d rows, want 1", len(components))
	}
	row, ok := components[0].(discord.ActionRowRequest)
	if !ok {
		t.Fatalf("component is %T, want an action row", components[0])
	}
	var out []discord.ButtonRequest
	for _, c := range row.Components {
		b, ok := c.(discord.ButtonRequest)
		if !ok {
			t.Fatalf("component is %T, want a button", c)
		}
		out = append(out, b)
	}
	return out
}

// shown describes buttons as "Label" or "Label (off)" for a disabled one.
func shown(bs []discord.ButtonRequest) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.Label
		if b.Disabled {
			out[i] += " (off)"
		}
	}
	return out
}

func TestTimerButtons(t *testing.T) {
	day := civil.Date{Year: 2026, Month: 12, Day: 13}
	tests := []struct {
		name       string
		t          session.Timer
		disableAll bool
		want       []string
	}{
		{"ready", session.Timer{State: session.Ready}, false, []string{"Start", "Stop", "Cancel"}},
		{"running", session.Timer{State: session.Running}, false, []string{"Start (off)", "Stop", "Cancel"}},
		{"review", session.Timer{State: session.Review}, false, []string{"Confirm", "+2", "DNF", "Delete"}},
		{"saving", session.Timer{State: session.Saving}, false, []string{"Confirm", "+2", "DNF", "Delete"}},
		{"a daily review", session.Timer{State: session.Review, DailyDate: day}, false, []string{"Confirm", "+2", "DNF"}},
		{"ready, disabled", session.Timer{State: session.Ready}, true, []string{"Start (off)", "Stop (off)", "Cancel (off)"}},
		{"review, disabled", session.Timer{State: session.Review}, true, []string{"Confirm (off)", "+2 (off)", "DNF (off)", "Delete (off)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.t.ID = "0a1b2c3d4e5f6071"
			got := shown(buttons(t, timerButtons(tt.t, tt.disableAll)))
			if !slices.Equal(got, tt.want) {
				t.Errorf("buttons %q, want %q", got, tt.want)
			}
		})
	}

	// Each button's custom ID names the timer and its action, and its color
	// is the one the timer has always shown.
	want := map[string]struct {
		id    string
		style discord.ButtonStyle
	}{
		"Start":   {"timer/0a1b2c3d4e5f6071/start", discord.ButtonSuccess},
		"Stop":    {"timer/0a1b2c3d4e5f6071/stop", discord.ButtonSecondary},
		"Cancel":  {"timer/0a1b2c3d4e5f6071/cancel", discord.ButtonDanger},
		"Confirm": {"timer/0a1b2c3d4e5f6071/confirm", discord.ButtonSuccess},
		"+2":      {"timer/0a1b2c3d4e5f6071/plus2", discord.ButtonSecondary},
		"DNF":     {"timer/0a1b2c3d4e5f6071/dnf", discord.ButtonDanger},
		"Delete":  {"timer/0a1b2c3d4e5f6071/delete", discord.ButtonDanger},
	}
	all := slices.Concat(
		buttons(t, TimerButtons(session.Timer{ID: "0a1b2c3d4e5f6071", State: session.Ready})),
		buttons(t, TimerButtons(session.Timer{ID: "0a1b2c3d4e5f6071", State: session.Review})),
	)
	for _, b := range all {
		if w := want[b.Label]; b.CustomID != w.id || b.Style != w.style {
			t.Errorf("%s: custom ID %q style %d, want %q style %d", b.Label, b.CustomID, b.Style, w.id, w.style)
		}
	}
}

// newTestTimer adds a 3x3 timer owned by ownerID, shown with the token "cmd".
func newTestTimer(timers *session.Store, day civil.Date) session.Timer {
	return timers.New(session.Timer{OwnerID: ownerID, Username: ownerName, Puzzle: puzzle.Cube3, DailyDate: day, AppID: appID, Token: "cmd"})
}

// review checks a review message: the time shown, and the review buttons.
func review(t *testing.T, msg discord.MessageRequest, timeShown string) {
	t.Helper()
	if len(msg.Embeds) != 1 {
		t.Fatalf("%d embeds, want 1", len(msg.Embeds))
	}
	e := msg.Embeds[0]
	want := "Time: **" + timeShown + "**\n\nConfirm to save, or adjust status."
	if e.Title != "Review Result" || e.Description != want || e.Color != embed.ColorOrange {
		t.Errorf("embed = %q %q %#x, want Review Result %q orange", e.Title, e.Description, e.Color, want)
	}
	if got := shown(buttons(t, msg.Components)); !slices.Equal(got, []string{"Confirm", "+2", "DNF", "Delete"}) {
		t.Errorf("buttons %q, want the review's", got)
	}
}

// The whole timer, as phase 5's done-when lists it: Start, Stop, +2, +2
// again, DNF, Confirm, with the message right at each step.
func TestTimerPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		timers := session.NewStore(session.IdleTimeout, nil)
		ao5 := solve.Mean{Duration: 11500 * time.Millisecond}
		rec := &fakeRecordSolve{res: usecase.RecordSolveResult{TimeID: 9, Ao5: &ao5}}
		h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
		tm := newTestTimer(timers, civil.Date{})
		id := func(action string) string { return timerCustomID(tm.ID, action) }

		msg := h.click(id(timerStart), ownerID, "t-start").update(t)
		if len(msg.Embeds) != 1 || msg.Embeds[0].Title != "Timer Started!" || msg.Embeds[0].Description != "Currently timing your **3x3** solve.\nClick **Stop** when you are finished." {
			t.Errorf("embeds = %+v, want Timer Started! for the 3x3", msg.Embeds)
		}
		if msg.Content != "" || msg.Files != nil {
			t.Errorf("content %q, files %v: want neither sent, so the message keeps its own", msg.Content, msg.Files)
		}
		if got := shown(buttons(t, msg.Components)); !slices.Equal(got, []string{"Start (off)", "Stop", "Cancel"}) {
			t.Errorf("buttons %q, want Start disabled", got)
		}

		time.Sleep(12345 * time.Millisecond)
		review(t, h.click(id(timerStop), ownerID, "t-stop").update(t), "12.34s")
		review(t, h.click(id(timerPlus2), ownerID, "t-plus2").update(t), "14.34s (+2)")
		review(t, h.click(id(timerPlus2), ownerID, "t-plus2-again").update(t), "12.34s")
		review(t, h.click(id(timerDNF), ownerID, "t-dnf").update(t), "DNF (12.34s)")

		s := h.click(id(timerConfirm), ownerID, "t-confirm")
		s.wantCalls(t, "callback 6", "edit")
		if s.callbacks[0].Data != nil {
			t.Errorf("deferral carries %+v, want nothing", s.callbacks[0].Data)
		}
		done := s.edits[0]
		if done.token != "t-confirm" || done.appID != appID {
			t.Errorf("edit through %d/%q, want the Confirm click's token", done.appID, done.token)
		}
		e := done.msg.Embeds[0]
		if e.Title != "Solve Completed!" || e.Description != "**cuber's 3x3** time is: **DNF**\nYour record has been saved.\n" || e.Color != embed.ColorGreen {
			t.Errorf("embed = %q %q %#x, want the saved DNF, green", e.Title, e.Description, e.Color)
		}
		if len(e.Fields) != 1 || e.Fields[0].Name != "Current Ao5" || e.Fields[0].Value != "11.50s" || e.Footer == nil || e.Footer.Text != "Puzzle: 3x3" {
			t.Errorf("fields %+v, footer %+v; want Current Ao5 11.50s and the puzzle", e.Fields, e.Footer)
		}
		if done.msg.Components == nil || len(done.msg.Components) != 0 {
			t.Errorf("components = %#v, want an empty list, which removes the buttons", done.msg.Components)
		}

		want := usecase.RecordSolveInput{DiscordID: ownerID, Username: ownerName, Puzzle: puzzle.Cube3, Attempt: solve.Attempt{Raw: 12340 * time.Millisecond, Penalty: solve.PenaltyDNF}}
		if rec.calls != 1 || rec.got[0] != want {
			t.Errorf("RecordSolve got %+v (%d calls), want %+v once", rec.got, rec.calls, want)
		}
		if _, ok := timers.Get(tm.ID); ok {
			t.Error("the timer is still stored after Confirm")
		}
		h.click(id(timerConfirm), ownerID, "t-late").ephemeral(t, embed.TimerGone)
	})
}

// A solve with new bests shows a line for each and for the new level, in gold,
// and both averages.
func TestTimerConfirmNewBests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		timers := session.NewStore(session.IdleTimeout, nil)
		ao5, ao12 := solve.Mean{Duration: 9 * time.Second}, solve.Mean{DNF: true}
		rec := &fakeRecordSolve{res: usecase.RecordSolveResult{New: usecase.NewBests{Single: true, Ao5: true, Ao12: true}, NewLevel: 20, Ao5: &ao5, Ao12: &ao12}}
		h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
		tm := newTestTimer(timers, civil.Date{})
		id := func(action string) string { return timerCustomID(tm.ID, action) }
		h.click(id(timerStart), ownerID, "t1")
		time.Sleep(8 * time.Second)
		h.click(id(timerStop), ownerID, "t2")
		h.click(id(timerPlus2), ownerID, "t3")

		e := h.click(id(timerConfirm), ownerID, "t4").edits[0].msg.Embeds[0]
		wantDesc := "**cuber's 3x3** time is: **10.00s (+2)**\n\n✨ **New Personal Best Single!**\n🎉 **New Personal Best Ao5!**\n🎊 **New Personal Best Ao12!**\n🏆 **You're now sub-20!**\n"
		if e.Description != wantDesc || e.Color != embed.ColorGold {
			t.Errorf("embed = %q %#x, want %q gold", e.Description, e.Color, wantDesc)
		}
		got := fmt.Sprint(e.Fields)
		want := fmt.Sprint([]discord.EmbedFieldRequest{{Name: "Current Ao5", Value: "9.00s", Inline: true}, {Name: "Current Ao12", Value: "DNF", Inline: true}})
		if got != want {
			t.Errorf("fields = %s, want %s", got, want)
		}
	})
}

// A saved 3x3 solve has the level roles checked, after its reply, with the
// roles the click came with. Another puzzle's doesn't, nor one not saved.
func TestTimerConfirmChecksLevelRoles(t *testing.T) {
	tests := []struct {
		name   string
		puzzle puzzle.Puzzle
		err    error // RecordSolve's
		want   []usecase.SyncLevelRolesInput
	}{
		{"3x3", puzzle.Cube3, nil, []usecase.SyncLevelRolesInput{{DiscordID: ownerID, GuildID: 300, RoleIDs: []int64{7, 120}}}},
		{"another puzzle", puzzle.Cube4, nil, nil},
		{"not saved", puzzle.Cube3, errors.New("database down"), nil},
		{"daily already entered", puzzle.Cube3, challenge.ErrAlreadyEntered, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timers := session.NewStore(session.IdleTimeout, nil)
			roles := &fakeSyncLevelRoles{}
			h := newHarness(t, Deps{
				Timers: timers, RecordSolve: &fakeRecordSolve{err: tt.err},
				LevelRoles: levelrole.NewCheck(roles, slog.New(slog.DiscardHandler)),
			})
			var before []string
			roles.onRun = func() { before = h.rr.since([3]int{}).calls }
			tm := timers.New(session.Timer{OwnerID: ownerID, Username: ownerName, Puzzle: tt.puzzle, AppID: appID, Token: "cmd"})
			h.click(timerCustomID(tm.ID, timerStart), ownerID, "t1")
			h.click(timerCustomID(tm.ID, timerStop), ownerID, "t2")
			h.click(timerCustomID(tm.ID, timerConfirm), ownerID, "t3")

			if !reflect.DeepEqual(roles.got, tt.want) {
				t.Errorf("checks = %+v, want %+v", roles.got, tt.want)
			}
			if len(tt.want) > 0 && (len(before) == 0 || before[len(before)-1] != "edit") {
				t.Errorf("sent before the check: %q, want the saved solve's edit last", before)
			}
		})
	}
}

// Clicks the timer refuses get a private line, or, for a click it can't take
// now, an acknowledgement that changes nothing; the timer stays as it was.
func TestTimerClickRefused(t *testing.T) {
	timers := session.NewStore(session.IdleTimeout, nil)
	h := newHarness(t, Deps{Timers: timers, RecordSolve: &fakeRecordSolve{}})
	tm := newTestTimer(timers, civil.Date{})
	id := func(action string) string { return timerCustomID(tm.ID, action) }

	h.click(id(timerStart), otherID, "intruder").ephemeral(t, embed.TimerNotYours)
	h.click(id(timerStop), ownerID, "too-soon").ephemeral(t, embed.TimerNotStarted)
	h.click(id(timerConfirm), ownerID, "confirm-too-soon").wantCalls(t, "callback 6")
	if got, _ := timers.Get(tm.ID); got.State != session.Ready || got.Token != "cmd" {
		t.Errorf("timer = %v with token %q, want Ready with the command's token", got.State, got.Token)
	}

	h.click(id(timerStart), ownerID, "start")
	s := h.click(id(timerStart), ownerID, "double-click")
	s.wantCalls(t, "callback 6")
	if s.callbacks[0].Data != nil {
		t.Errorf("a stale click got %+v, want a bare acknowledgement", s.callbacks[0].Data)
	}
	if got, _ := timers.Get(tm.ID); got.Token != "start" {
		t.Errorf("token %q, want the last click that changed the timer", got.Token)
	}

	h.click(timerCustomID("0123456789abcdef", timerStart), ownerID, "lost").ephemeral(t, embed.TimerGone)
}

// A second Confirm while the first is saving is acknowledged and saves
// nothing, as is any other click then.
func TestTimerConfirmTwice(t *testing.T) {
	timers := session.NewStore(session.IdleTimeout, nil)
	rec := &fakeRecordSolve{}
	h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
	tm := newTestTimer(timers, civil.Date{})
	id := func(action string) string { return timerCustomID(tm.ID, action) }
	h.click(id(timerStart), ownerID, "t1")
	h.click(id(timerStop), ownerID, "t2")

	var second, plus2 sent
	rec.during = func() {
		second = h.click(id(timerConfirm), ownerID, "confirm-again")
		plus2 = h.click(id(timerPlus2), ownerID, "plus2-while-saving")
	}
	first := h.click(id(timerConfirm), ownerID, "confirm")

	for name, s := range map[string]sent{"second Confirm": second, "+2": plus2} {
		s.wantCalls(t, "callback 6")
		if s.callbacks[0].Data != nil {
			t.Errorf("%s while saving got %+v, want a bare acknowledgement", name, s.callbacks[0].Data)
		}
	}
	if rec.calls != 1 || rec.got[0].Attempt.Penalty != solve.PenaltyNone {
		t.Errorf("RecordSolve ran %d times with %+v, want once, without the +2", rec.calls, rec.got)
	}
	if n := len(first.edits); n != 1 || first.edits[0].msg.Embeds[0].Title != "Solve Completed!" {
		t.Errorf("first Confirm's edits = %+v, want Solve Completed!", first.edits)
	}
}

// When saving fails, the review comes back with a line saying so, the error
// reaches the log, and Confirm can be pressed again.
func TestTimerConfirmFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		timers := session.NewStore(session.IdleTimeout, nil)
		rec := &fakeRecordSolve{err: errors.New("postgres: connection refused")}
		h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
		tm := newTestTimer(timers, civil.Date{})
		id := func(action string) string { return timerCustomID(tm.ID, action) }
		h.click(id(timerStart), ownerID, "t1")
		time.Sleep(10 * time.Second)
		h.click(id(timerStop), ownerID, "t2")

		s := h.click(id(timerConfirm), ownerID, "t3")
		s.wantCalls(t, "callback 6", "edit")
		msg := s.edits[0].msg
		wantDesc := "Time: **10.00s**\n\nConfirm to save, or adjust status.\n\n" + embed.SaveFailed
		if msg.Embeds[0].Description != wantDesc {
			t.Errorf("description %q, want %q", msg.Embeds[0].Description, wantDesc)
		}
		if got := shown(buttons(t, msg.Components)); !slices.Equal(got, []string{"Confirm", "+2", "DNF", "Delete"}) {
			t.Errorf("buttons %q, want the review's, to try again", got)
		}
		if got, _ := timers.Get(tm.ID); got.State != session.Review {
			t.Fatalf("state %v, want Review", got.State)
		}

		rec.err = nil
		s = h.click(id(timerConfirm), ownerID, "t4")
		if s.edits[0].msg.Embeds[0].Title != "Solve Completed!" || rec.calls != 2 {
			t.Errorf("second Confirm showed %q after %d saves, want Solve Completed! after 2", s.edits[0].msg.Embeds[0].Title, rec.calls)
		}
	})
}

// A daily timer has no Delete, saves for its own date, and, if the user
// already has an entry for that day, says so and ends.
func TestTimerDaily(t *testing.T) {
	day := civil.Date{Year: 2026, Month: 12, Day: 13}
	timers := session.NewStore(session.IdleTimeout, nil)
	rec := &fakeRecordSolve{err: fmt.Errorf("postgres: insert daily solve %s: %w", day, challenge.ErrAlreadyEntered)}
	h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
	tm := newTestTimer(timers, day)
	id := func(action string) string { return timerCustomID(tm.ID, action) }
	h.click(id(timerStart), ownerID, "t1")

	msg := h.click(id(timerStop), ownerID, "t2").update(t)
	if got := shown(buttons(t, msg.Components)); !slices.Equal(got, []string{"Confirm", "+2", "DNF"}) {
		t.Errorf("buttons %q, want no Delete on a daily timer", got)
	}
	h.click(id(timerDelete), ownerID, "t3").wantCalls(t, "callback 6")

	s := h.click(id(timerConfirm), ownerID, "t4")
	s.wantCalls(t, "callback 6", "edit")
	if e := s.edits[0].msg.Embeds[0]; !reflect.DeepEqual(e, embed.DailyNotSaved()) || len(s.edits[0].msg.Components) != 0 || s.edits[0].msg.Components == nil {
		t.Errorf("edit = %+v, want the daily-not-saved embed with the buttons removed", s.edits[0].msg)
	}
	if rec.got[0].DailyDate != day {
		t.Errorf("saved for %v, want the timer's date %v", rec.got[0].DailyDate, day)
	}
	if _, ok := timers.Get(tm.ID); ok {
		t.Error("the timer is still stored, though its attempt can't be entered")
	}
}

func TestTimerDeleteAndCancel(t *testing.T) {
	timers := session.NewStore(session.IdleTimeout, nil)
	h := newHarness(t, Deps{Timers: timers, RecordSolve: &fakeRecordSolve{}})

	stopped := newTestTimer(timers, civil.Date{})
	h.click(timerCustomID(stopped.ID, timerStart), ownerID, "t1")
	h.click(timerCustomID(stopped.ID, timerStop), ownerID, "t2")
	msg := h.click(timerCustomID(stopped.ID, timerDelete), ownerID, "t3").update(t)
	if len(msg.Embeds) != 1 || !reflect.DeepEqual(msg.Embeds[0], embed.SolveDiscarded()) || msg.Components == nil || len(msg.Components) != 0 {
		t.Errorf("after Delete: %+v, want Solve Discarded with the buttons removed", msg)
	}

	running := newTestTimer(timers, civil.Date{})
	h.click(timerCustomID(running.ID, timerStart), ownerID, "t4")
	msg = h.click(timerCustomID(running.ID, timerCancel), ownerID, "t5").update(t)
	if len(msg.Embeds) != 1 || !reflect.DeepEqual(msg.Embeds[0], embed.TimerCancelled()) {
		t.Errorf("after Cancel: embeds %+v, want Timer Cancelled", msg.Embeds)
	}
	if got := shown(buttons(t, msg.Components)); !slices.Equal(got, []string{"Start (off)", "Stop (off)", "Cancel (off)"}) {
		t.Errorf("after Cancel: buttons %q, want all disabled", got)
	}

	for _, tm := range []session.Timer{stopped, running} {
		if _, ok := timers.Get(tm.ID); ok {
			t.Errorf("timer %s is still stored", tm.ID)
		}
	}
}

// A timer that times out says so on its message, through the latest click's
// token, with its buttons disabled.
func TestTimerExpired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		editor := &recordingResponder{}
		timers := session.NewStore(session.IdleTimeout, TimerExpired(editor, slog.New(slog.DiscardHandler)))
		h := newHarness(t, Deps{Timers: timers, RecordSolve: &fakeRecordSolve{}})
		tm := newTestTimer(timers, civil.Date{})

		time.Sleep(5 * time.Minute)
		h.click(timerCustomID(tm.ID, timerStart), ownerID, "t-start")
		time.Sleep(session.RunningTimeout - time.Minute)
		synctest.Wait()
		if edits := editor.since([3]int{}).edits; len(edits) != 0 {
			t.Fatalf("timed out a minute early: %+v", edits)
		}

		time.Sleep(time.Minute)
		synctest.Wait()
		edits := editor.since([3]int{}).edits
		if len(edits) != 1 {
			t.Fatalf("%d timeout edits, want 1", len(edits))
		}
		e := edits[0]
		if e.appID != appID || e.token != "t-start" {
			t.Errorf("edited through %d/%q, want the Start click's token", e.appID, e.token)
		}
		if e.msg.Content != embed.TimerTimedOut || e.msg.Embeds != nil {
			t.Errorf("edit = %q with embeds %+v, want the timeout line and the embed left as it is", e.msg.Content, e.msg.Embeds)
		}
		if got := shown(buttons(t, e.msg.Components)); !slices.Equal(got, []string{"Start (off)", "Stop (off)", "Cancel (off)"}) {
			t.Errorf("buttons %q, want all disabled", got)
		}
		h.click(timerCustomID(tm.ID, timerStop), ownerID, "late").ephemeral(t, embed.TimerGone)
	})
}

// A panic while saving puts the timer back in Review, so Confirm can be pressed
// again, and the timer can still time out. Left in Saving, every later click
// would be acknowledged and ignored, and the timer would never time out.
func TestTimerConfirmPanics(t *testing.T) {
	timers := session.NewStore(session.IdleTimeout, nil)
	rec := &fakeRecordSolve{during: func() { panic("unexpected") }}
	h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
	tm := newTestTimer(timers, civil.Date{})
	id := func(action string) string { return timerCustomID(tm.ID, action) }
	h.click(id(timerStart), ownerID, "t1")
	h.click(id(timerStop), ownerID, "t2")

	s := h.click(id(timerConfirm), ownerID, "t3")
	s.wantCalls(t, "callback 6", "edit")
	if s.edits[0].msg.Content != embed.CommandFailed {
		t.Errorf("edit = %+v, want the router's error line", s.edits[0].msg)
	}
	if got, _ := timers.Get(tm.ID); got.State != session.Review {
		t.Fatalf("state %v after the panic, want Review", got.State)
	}

	rec.during = nil
	s = h.click(id(timerConfirm), ownerID, "t4")
	s.wantCalls(t, "callback 6", "edit")
	if s.edits[0].msg.Embeds[0].Title != "Solve Completed!" || rec.calls != 2 {
		t.Errorf("Confirm after the panic showed %+v after %d saves, want Solve Completed! after 2", s.edits[0].msg, rec.calls)
	}
}

// A deferral Discord refuses stops Confirm before anything is saved, and the
// timer goes back to Review.
func TestTimerConfirmDeferralFails(t *testing.T) {
	timers := session.NewStore(session.IdleTimeout, nil)
	rec := &fakeRecordSolve{}
	h := newHarness(t, Deps{Timers: timers, RecordSolve: rec})
	tm := newTestTimer(timers, civil.Date{})
	id := func(action string) string { return timerCustomID(tm.ID, action) }
	h.click(id(timerStart), ownerID, "t1")
	h.click(id(timerStop), ownerID, "t2")

	h.rr.fail(errors.New("discord: POST /interactions/{id}/{token}/callback: 503"), nil)
	h.click(id(timerConfirm), ownerID, "t3").wantCalls(t, "callback 6")
	if rec.calls != 0 {
		t.Errorf("RecordSolve ran %d times, want none without the deferral", rec.calls)
	}
	if got, _ := timers.Get(tm.ID); got.State != session.Review {
		t.Fatalf("state %v, want Review", got.State)
	}

	h.rr.fail(nil, nil)
	s := h.click(id(timerConfirm), ownerID, "t4")
	if len(s.edits) != 1 || s.edits[0].msg.Embeds[0].Title != "Solve Completed!" || rec.calls != 1 {
		t.Errorf("Confirm once Discord answers: edits %+v after %d saves, want Solve Completed! after 1", s.edits, rec.calls)
	}
}

// The timeout's edit is logged: Info when it goes through, a Warn naming the
// timer when Discord refuses it, such as for a message someone deleted. The
// token never reaches the log.
func TestTimerExpiredLogs(t *testing.T) {
	tm := session.Timer{ID: "0a1b2c3d4e5f6071", OwnerID: ownerID, State: session.Review, AppID: appID, Token: "t-latest"}
	tests := []struct {
		name     string
		editErr  error
		want     string
		mustMiss string
	}{
		{"edited", nil, `level=INFO msg="component: timer timed out" timer=0a1b2c3d4e5f6071`, "level=WARN"},
		{"refused", errors.New("discord: PATCH /webhooks/{app}/{token}/messages/@original: 404 Unknown Message"),
			`level=WARN msg="component: mark timer timed out"`, "level=INFO"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			editor := &recordingResponder{editErr: tt.editErr}
			var buf bytes.Buffer
			TimerExpired(editor, slog.New(slog.NewTextHandler(&buf, nil)))(tm)

			edits := editor.since([3]int{}).edits
			if len(edits) != 1 || edits[0].appID != appID || edits[0].token != "t-latest" || edits[0].msg.Content != embed.TimerTimedOut {
				t.Fatalf("edits = %+v, want the timeout line through the timer's token", edits)
			}
			if got := shown(buttons(t, edits[0].msg.Components)); !slices.Equal(got, []string{"Confirm (off)", "+2 (off)", "DNF (off)", "Delete (off)"}) {
				t.Errorf("buttons %q, want the review's, disabled", got)
			}
			out := buf.String()
			if !strings.Contains(out, tt.want) || !strings.Contains(out, "timer=0a1b2c3d4e5f6071") || strings.Contains(out, tt.mustMiss) {
				t.Errorf("log = %q, want %q naming the timer, and no %q", out, tt.want, tt.mustMiss)
			}
			if strings.Contains(out, "t-latest") {
				t.Errorf("log = %q, shows the interaction token", out)
			}
		})
	}
}
