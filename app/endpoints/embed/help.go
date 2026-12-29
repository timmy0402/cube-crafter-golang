package embed

import "cubecrafter/app/adapter/discord"

// Help is the /help embed: one field per command or group of related commands.
func Help() discord.EmbedRequest {
	return discord.EmbedRequest{
		Title:       "Cube Crafter Help",
		Description: "Available commands for tracking and improving your solves:",
		Color:       ColorBlue,
		Fields: []discord.EmbedFieldRequest{
			{Name: "/scramble", Value: "Generate a scramble for various puzzles"},
			{Name: "/sessions", Value: "Generate multiple scrambles of the same puzzles"},
			{Name: "/solve", Value: "Get a solution for a scramble"},
			{Name: "/stopwatch", Value: "Interactive timer to record your solves"},
			{Name: "/time", Value: "View your recent times and WCA averages"},
			{Name: "/adjust_time", Value: "Add 2 seconds penalty or flag as DNF"},
			{Name: "/delete_time", Value: "Remove an incorrect time record"},
			{Name: "/personal_bests", Value: "View your personal bests for the specified puzzle, and your 3x3 level (sub-30, sub-20…)"},
			{Name: "/oll / /pll", Value: "Reference library for CFOP algorithms"},
			{Name: "/train", Value: "Practice PLL, OLL and F2L cases with scrambles that lead to them"},
			{Name: "/check", Value: "Check whether your solution solves a scramble"},
			{Name: "/daily", Value: "Start your daily section with timer"},
			{Name: "/leaderboard", Value: "Get your server daily leaderboard"},
			{Name: "/reminder set / disable / show", Value: "Opt in to a daily reminder DM at your chosen time + timezone"},
			{Name: "/level_roles on / off", Value: "For server admins: give members a role for their 3x3 level (sub-30, sub-20…)"},
		},
	}
}
