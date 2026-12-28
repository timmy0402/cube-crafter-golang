package component

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
)

// The custom IDs of /oll's and /pll's components carry the whole state: the
// set, the owner, and for the buttons the group and page they move from. So
// paging keeps no state in the bot, works after a restart and never expires.
//
//	alg/{set}/{owner}                         the group menu
//	alg/{set}/{owner}/{group}/{page}/{dir}    Back (dir "back") and Next ("next")
//
// group is the group's slug, page counts from 0. The longest ID, a PLL
// button's, is about 60 characters, under Discord's 100.
const (
	algBack = "back"
	algNext = "next"
	// algNoGroup is the group part of the buttons' IDs before a group is
	// chosen. The buttons are disabled then, so it never arrives.
	algNoGroup = "none"
)

// algMenuID is the custom ID of the group menu.
func algMenuID(s catalog.Set, owner int64) string {
	return "alg/" + s.Key() + "/" + strconv.FormatInt(owner, 10)
}

// algButtonID is the custom ID of a paging button on page of group.
func algButtonID(s catalog.Set, owner int64, group string, page int, dir string) string {
	return algMenuID(s, owner) + "/" + group + "/" + strconv.Itoa(page) + "/" + dir
}

// AlgorithmView is the message /oll or /pll shows owner: page (from 0) of
// group, or, for the zero Group, a prompt to choose one. Below it are the
// group menu, then Back and Next, each disabled where it can't go. The case's
// picture, if images has it, is uploaded with the message as {id}.png.
func AlgorithmView(s catalog.Set, owner int64, group catalog.Group, page int, images catalog.Images) discord.MessageRequest {
	var msg discord.MessageRequest
	slug := algNoGroup
	backOff, nextOff := true, true
	if group.Slug == "" {
		msg.Embeds = []discord.EmbedRequest{embed.NoAlgorithmSelected()}
	} else {
		slug = group.Slug
		c := group.Cases[page]
		var imageFile string
		if img, ok := images.Get(s, c.ID); ok {
			imageFile = c.ID + ".png"
			msg.Files = []discord.File{{Name: imageFile, Data: img}}
		}
		msg.Embeds = []discord.EmbedRequest{embed.AlgorithmPage(s, group.Name, c, page+1, len(group.Cases), imageFile)}
		backOff, nextOff = page == 0, page == len(group.Cases)-1
	}

	groups := catalog.Groups(s)
	options := make([]discord.SelectOptionRequest, len(groups))
	for i, g := range groups {
		options[i] = discord.SelectOptionRequest{Label: g.Name, Value: g.Slug}
	}
	menu := discord.StringSelectRequest{
		CustomID:    algMenuID(s, owner),
		Options:     options,
		Placeholder: embed.AlgorithmGroupPlaceholder,
	}
	button := func(label, dir string, disabled bool) discord.ButtonRequest {
		return discord.ButtonRequest{
			Style:    discord.ButtonSecondary,
			Label:    label,
			CustomID: algButtonID(s, owner, slug, page, dir),
			Disabled: disabled,
		}
	}
	msg.Components = []discord.ComponentRequest{
		discord.ActionRowRequest{Components: []discord.ComponentRequest{menu}},
		discord.ActionRowRequest{Components: []discord.ComponentRequest{
			button("Back", algBack, backOff),
			button("Next", algNext, nextOff),
		}},
	}
	return msg
}

// algorithmRoutes are the routes of the group menu and the paging buttons.
// Only the user who used the command may click them.
func algorithmRoutes(images catalog.Images) []Route {
	return []Route{
		{"alg/{set}/{owner}", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			s, refusal := algOwner(ctx, in)
			if refusal != nil {
				return refusal, nil
			}
			if len(in.Component.Values) != 1 {
				return nil, fmt.Errorf("component: algorithm group menu: %d values, want 1", len(in.Component.Values))
			}
			g, ok := catalog.GroupBySlug(s, in.Component.Values[0])
			if !ok {
				return ephemeral(embed.UnknownComponent), nil
			}
			return algorithmUpdate(AlgorithmView(s, in.User.ID, g, 0, images)), nil
		}},
		{"alg/{set}/{owner}/{group}/{page}/{dir}", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			s, refusal := algOwner(ctx, in)
			if refusal != nil {
				return refusal, nil
			}
			g, ok := catalog.GroupBySlug(s, endpoints.PathValue(ctx, "group"))
			page, err := strconv.Atoi(endpoints.PathValue(ctx, "page"))
			if !ok || err != nil {
				return ephemeral(embed.UnknownComponent), nil
			}
			switch endpoints.PathValue(ctx, "dir") {
			case algBack:
				page--
			case algNext:
				page++
			default:
				return ephemeral(embed.UnknownComponent), nil
			}
			if page < 0 || page >= len(g.Cases) {
				// A click from a page the message has already left, such as a
				// fast second Next on the last page but one.
				return acknowledge(), nil
			}
			return algorithmUpdate(AlgorithmView(s, in.User.ID, g, page, images)), nil
		}},
	}
}

// algOwner reads the set from a component's custom ID and checks that the
// user clicking is its owner. It returns the reply that refuses the click, or
// nil if the click may go on.
func algOwner(ctx context.Context, in *discord.Interaction) (catalog.Set, *discord.InteractionCallbackRequest) {
	s, ok := catalog.ParseSet(endpoints.PathValue(ctx, "set"))
	owner, err := strconv.ParseInt(endpoints.PathValue(ctx, "owner"), 10, 64)
	if !ok || !slices.Contains(catalog.Sets, s) || err != nil {
		return 0, ephemeral(embed.UnknownComponent)
	}
	if in.User.ID != owner {
		return 0, ephemeral(embed.AlgorithmNotYours)
	}
	return s, nil
}

// algorithmUpdate replaces the message the component is on with msg. A page
// with no picture removes the previous page's: the edit keeps only the files
// it lists.
func algorithmUpdate(msg discord.MessageRequest) *discord.InteractionCallbackRequest {
	if len(msg.Files) == 0 {
		msg.Attachments = []discord.AttachmentRequest{}
	}
	return &discord.InteractionCallbackRequest{Type: discord.CallbackUpdateMessage, Data: &msg}
}
