package embed

import (
	"fmt"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
)

// AlgorithmNotYours refuses a click on someone else's /oll or /pll.
const AlgorithmNotYours = "This view is not for you."

// AlgorithmGroupPlaceholder is the group menu's text before a choice.
const AlgorithmGroupPlaceholder = "Choose a group..."

// NoAlgorithmSelected is /oll's and /pll's embed before a group is chosen.
func NoAlgorithmSelected() discord.EmbedRequest {
	return discord.EmbedRequest{
		Title:       "No algorithms selected",
		Description: "Please select a group from the menu.",
		Color:       ColorRed,
	}
}

// AlgorithmPage is the embed of case c, page i of n (counted from 1) of
// group. imageFile is the name of c's picture uploaded with the message, or
// empty if there is none.
func AlgorithmPage(s catalog.Set, group string, c catalog.Case, i, n int, imageFile string) discord.EmbedRequest {
	e := discord.EmbedRequest{
		Title:  fmt.Sprintf("%s Algorithms: %s", s.Name(), group),
		Color:  setColor(s),
		Fields: []discord.EmbedFieldRequest{{Name: s.Name() + " " + c.ID, Value: c.Moves}},
		Footer: &discord.EmbedFooterRequest{Text: fmt.Sprintf("Algorithm %d/%d", i, n)},
	}
	if imageFile != "" {
		e.Image = &discord.EmbedImageRequest{URL: "attachment://" + imageFile}
	}
	return e
}

// setColor is the color of set s in the guides and in /train.
func setColor(s catalog.Set) int {
	switch s {
	case catalog.OLL:
		return ColorYellow
	case catalog.PLL:
		return ColorGreen
	}
	return ColorAzure
}
