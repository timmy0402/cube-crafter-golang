// Package user holds the bot's user: the link between a Discord account and the
// rows that belong to it.
package user

// User is a Discord user the bot has seen. Every other table refers to ID;
// Discord refers to DiscordID.
type User struct {
	ID        int64  // users.user_id
	DiscordID int64  // the Discord snowflake
	Name      string // the Discord username, refreshed whenever the user is seen
}
