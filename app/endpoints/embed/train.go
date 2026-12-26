package embed

import (
	"fmt"
	"strings"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
)

// The labels of /train's buttons.
const (
	TrainShowLabel = "Show algorithm"
	TrainNextLabel = "Next"
)

// TrainNotYours refuses a click on the Next of someone else's /train.
const TrainNotYours = "Only the person who used this command can go to the next scramble. Use `/train` to get your own."

// UnknownCase refuses a case that set s doesn't have, and says which it has.
func UnknownCase(s catalog.Set) string {
	ids := catalog.CaseIDs(s)
	if s == catalog.PLL {
		return fmt.Sprintf("%s has cases %s.", s.Name(), strings.Join(ids, ", "))
	}
	return fmt.Sprintf("%s has cases %s to %s.", s.Name(), ids[0], ids[len(ids)-1])
}

// Train is /train's embed: the moves that lead to a case of s, and their
// picture, uploaded with the message as imageFile. chosen is the ID of the case
// the user asked for, or empty for a random one, which isn't named so that the
// user can practice recognizing it.
func Train(s catalog.Set, chosen, moves, imageFile string) discord.EmbedRequest {
	name := s.Name()
	if chosen != "" {
		name += " " + chosen
	}
	where := "the case is on top"
	if s == catalog.F2L {
		where = "the pair goes in the front right slot"
	}
	return discord.EmbedRequest{
		Title:       fmt.Sprintf("Your %s Scramble", name),
		Description: moves,
		Color:       setColor(s),
		Image:       &discord.EmbedImageRequest{URL: "attachment://" + imageFile},
		Footer:      &discord.EmbedFooterRequest{Text: "Don't turn the cube over after scrambling: " + where + "."},
	}
}

// TrainFailed replaces /train's embed when the Scrambler fails. The Next button
// stays below it.
func TrainFailed() discord.EmbedRequest {
	return discord.EmbedRequest{
		Title:       "No Scramble",
		Description: "Failed to retrieve scramble. Press **" + TrainNextLabel + "** to try again.",
		Color:       ColorRed,
	}
}

// TrainAlgorithm answers Show algorithm: case c of s with its moves. imageFile
// is the name of its picture uploaded with the message, or empty if there is
// none.
func TrainAlgorithm(s catalog.Set, c catalog.Case, imageFile string) discord.EmbedRequest {
	e := discord.EmbedRequest{
		Title:       s.Name() + " " + c.ID,
		Description: c.Moves,
		Color:       setColor(s),
		Footer:      &discord.EmbedFooterRequest{Text: "You may need to turn U first."},
	}
	if imageFile != "" {
		e.Image = &discord.EmbedImageRequest{URL: "attachment://" + imageFile}
	}
	return e
}
