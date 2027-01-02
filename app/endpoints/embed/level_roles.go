package embed

import (
	"fmt"
	"strings"

	"cubecrafter/app/domain/level"
)

// Replies of /level_roles. Only the admin who used it sees them.
const (
	// LevelRolesNoPermission answers /level_roles on when the bot may not
	// manage roles.
	LevelRolesNoPermission = "I need the **Manage Roles** permission. Turn it on for my role in Server Settings > Roles, then use `/level_roles on` again."
	// LevelRolesAlreadyOff answers /level_roles off in a server that has them
	// off.
	LevelRolesAlreadyOff = "Level roles are already off."
)

// LevelRoleName is the name of the role the bot creates for l.
func LevelRoleName(l level.Level) string { return levelName(l) }

// LevelRolesOn confirms /level_roles on, after created roles were created. It
// names the roles in tooHigh, which an admin has to move first.
func LevelRolesOn(created int, tooHigh []level.Level) string {
	var b strings.Builder
	b.WriteString("Level roles are on.")
	if created > 0 {
		fmt.Fprintf(&b, " I created %s.", roleCount(created))
	}
	b.WriteString("\n\nMembers get the role of their 3x3 level, from their best Ao12, the next time they save a 3x3 solve or use `/personal_bests`." +
		"\n\nYou can rename, color and move the roles. If you delete one, members get the next slower one." +
		"\n\nMembers time themselves, so don't give these roles any permissions.")
	if len(tooHigh) > 0 {
		b.WriteString("\n\n**I can't give these roles, because they aren't below my own:** " + roleNames(tooHigh) +
			". Move my role above them in Server Settings > Roles, then use `/level_roles on` again.")
	}
	return b.String()
}

// LevelRolesFull answers /level_roles on when the server has as many roles as
// Discord allows, after created were created.
func LevelRolesFull(created int) string {
	s := "This server has as many roles as Discord allows, so I can't create"
	if created > 0 {
		s += " the rest. I created " + roleCount(created) + "."
	} else {
		s += " the level roles."
	}
	return s + " Delete roles you don't need, then use `/level_roles on` again."
}

// LevelRolesOff confirms /level_roles off, after deleted roles were deleted. It
// names the roles in left, which the bot may not delete.
func LevelRolesOff(deleted int, left []level.Level) string {
	s := "Level roles are off."
	if deleted > 0 {
		s += " I deleted " + roleCount(deleted) + "."
	}
	if len(left) > 0 {
		s += "\n\n**I may not delete these roles:** " + roleNames(left) + ". You can delete them in Server Settings > Roles."
	}
	return s
}

func roleCount(n int) string {
	if n == 1 {
		return "1 role"
	}
	return fmt.Sprintf("%d roles", n)
}

func roleNames(levels []level.Level) string {
	names := make([]string, len(levels))
	for i, l := range levels {
		names[i] = LevelRoleName(l)
	}
	return strings.Join(names, ", ")
}
