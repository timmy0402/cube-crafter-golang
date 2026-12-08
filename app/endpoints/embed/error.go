package embed

// Error replies the router sends, visible only to the user who used the
// command.
const (
	// UnknownCommand answers a command the bot has no handler for, such as one
	// left over from an older registration.
	UnknownCommand = "This command isn't available right now."
	// CommandFailed answers a command whose handler failed.
	CommandFailed = "Something went wrong while running this command. Please try again."
)
