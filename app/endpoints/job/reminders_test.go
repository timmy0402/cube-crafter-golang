package job

import (
	"slices"
	"testing"

	"cubecrafter/app/adapter/discord"
)

// The reminder goes to the user as a direct message, in the words of the
// Python bot's reminder.
func TestDMReminderText(t *testing.T) {
	sender := &fakeDMSender{}
	if err := (DMReminder{Sender: sender}).RemindDaily(t.Context(), 500); err != nil {
		t.Fatal(err)
	}
	want := discord.MessageRequest{Content: "⏰ Time for your daily Rubik's scramble! Run `/daily` in any server with the bot. \n Please give us a vote or review on https://top.gg/bot/1197268536918278236"}
	if !slices.Equal(sender.users, []int64{500}) || len(sender.messages) != 1 || sender.messages[0].Content != want.Content {
		t.Fatalf("sent %v to %v, want %q to 500", sender.messages, sender.users, want.Content)
	}
}
