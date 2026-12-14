package embed

// Error replies the router sends. Only the user who used the command sees
// them, unless the command had already deferred: Discord keeps the visibility
// the deferral set, so they are then public.
const (
	// UnknownCommand answers a command the bot has no handler for, such as one
	// left over from an older registration.
	UnknownCommand = "This command isn't available right now."
	// CommandFailed answers a command whose handler failed.
	CommandFailed = "Something went wrong while running this command. Please try again."
	// UnknownComponent answers a button, menu or form the bot has no route
	// for, such as one on a message sent by an older version of the bot.
	UnknownComponent = "This button is no longer active."
)
