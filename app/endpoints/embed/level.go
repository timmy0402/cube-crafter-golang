package embed

import (
	"fmt"
	"time"

	"cubecrafter/app/domain/level"
)

// levelName shows a level on its own: "Sub-20".
func levelName(l level.Level) string { return fmt.Sprintf("Sub-%d", l) }

// levelGoal shows a level inside a sentence: "sub-20".
func levelGoal(l level.Level) string { return fmt.Sprintf("sub-%d", l) }

// levelProgress shows the level of a best Ao12, nil when there is none, and
// how much faster it has to be for the next level.
func levelProgress(ao12 *time.Duration) string {
	if ao12 == nil {
		return "No level yet · you need an Ao12 (12 solves in a row, at most one DNF)"
	}
	l := level.Of(ao12)
	name := "No level yet"
	if l != 0 {
		name = "**" + levelName(l) + "**"
	}
	next, ok := l.Next()
	if !ok {
		return name + " · the top level"
	}
	return name + " · " + Seconds(next.Gap(*ao12)) + " to go to " + levelGoal(next)
}
