package component

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
)

// The custom IDs of /train's buttons carry the whole state, as those of /oll
// and /pll do, so the buttons work after a restart and never expire.
//
//	train/show/{set}/{case}            Show algorithm, for the case of the scramble shown
//	train/next/{set}/{owner}/{case}    Next, for the case the owner chose, or trainRandom
//
// The longest is 41 characters, under Discord's 100.

// trainRandom is the case part of Next's custom ID when no case was chosen.
const trainRandom = "random"

// trainImageFile is the name of the picture uploaded with a scramble. It must
// not give the case away.
const trainImageFile = "rubiks_cube.png"

// trainShowID is the custom ID of Show algorithm for case caseID.
func trainShowID(s catalog.Set, caseID string) string {
	return "train/show/" + s.Key() + "/" + caseID
}

// trainNextID is the custom ID of Next. chosen is the ID of the case owner
// chose, or empty for random ones.
func trainNextID(s catalog.Set, owner int64, chosen string) string {
	if chosen == "" {
		chosen = trainRandom
	}
	return "train/next/" + s.Key() + "/" + strconv.FormatInt(owner, 10) + "/" + chosen
}

// TrainView asks for a scramble that leads to the case of s with ID chosen, or
// to a random one if chosen is empty, and returns the message that shows it to
// owner: the scramble with its picture, then Show algorithm and Next. Call it
// after a deferral.
//
// When it fails, it returns both the error and a message to send, which says so
// and has only Next, to try again. The message holds everything in its embed,
// and no Content: an edit can't clear Content, so the next scramble would still
// show the failure.
func TrainView(ctx context.Context, uc GetTrainerCase, s catalog.Set, owner int64, chosen string) (discord.MessageRequest, error) {
	next := discord.ButtonRequest{
		Style:    discord.ButtonPrimary,
		Label:    embed.TrainNextLabel,
		CustomID: trainNextID(s, owner, chosen),
	}
	failed := func(err error) (discord.MessageRequest, error) {
		return discord.MessageRequest{
			Embeds:      []discord.EmbedRequest{embed.TrainFailed()},
			Components:  trainRow(next),
			Attachments: []discord.AttachmentRequest{}, // removes the last scramble's picture
		}, err
	}

	tc, err := uc.Execute(ctx, s.Key(), chosen)
	if err != nil {
		return failed(err)
	}
	c, ok := catalog.FindCase(s, tc.ID)
	if !ok {
		// Show algorithm would have nothing to show.
		return failed(fmt.Errorf("component: /train: %s has no case %q", s.Name(), tc.ID))
	}
	picture, err := base64.StdEncoding.DecodeString(tc.Scramble.Image)
	if err != nil {
		return failed(fmt.Errorf("component: /train: decode the picture: %w", err))
	}
	show := discord.ButtonRequest{
		Style:    discord.ButtonSecondary,
		Label:    embed.TrainShowLabel,
		CustomID: trainShowID(s, c.ID),
	}
	return discord.MessageRequest{
		Embeds:     []discord.EmbedRequest{embed.Train(s, chosen, tc.Scramble.Text, trainImageFile)},
		Files:      []discord.File{{Name: trainImageFile, Data: picture}},
		Components: trainRow(show, next),
	}, nil
}

// trainRow is one row of buttons.
func trainRow(buttons ...discord.ComponentRequest) []discord.ComponentRequest {
	return []discord.ComponentRequest{discord.ActionRowRequest{Components: buttons}}
}

// trainRoutes are the routes of /train's buttons. Anyone may see the algorithm,
// privately, so that others can practice the same scramble; only the user who
// used the command may replace the scramble.
func trainRoutes(uc GetTrainerCase, images catalog.Images) []Route {
	return []Route{
		{"train/show/{set}/{case}", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			s, ok := catalog.ParseSet(endpoints.PathValue(ctx, "set"))
			if !ok {
				return ephemeral(embed.UnknownComponent), nil
			}
			c, ok := catalog.FindCase(s, endpoints.PathValue(ctx, "case"))
			if !ok {
				return ephemeral(embed.UnknownComponent), nil
			}
			msg := discord.MessageRequest{Flags: discord.MessageFlagEphemeral}
			var imageFile string
			if img, ok := images.Get(s, c.ID); ok {
				imageFile = c.ID + ".png"
				msg.Files = []discord.File{{Name: imageFile, Data: img}}
			}
			msg.Embeds = []discord.EmbedRequest{embed.TrainAlgorithm(s, c, imageFile)}
			return &discord.InteractionCallbackRequest{Type: discord.CallbackChannelMessage, Data: &msg}, nil
		}},
		{"train/next/{set}/{owner}/{case}", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			s, ok := catalog.ParseSet(endpoints.PathValue(ctx, "set"))
			owner, err := strconv.ParseInt(endpoints.PathValue(ctx, "owner"), 10, 64)
			if !ok || err != nil {
				return ephemeral(embed.UnknownComponent), nil
			}
			var chosen string
			if id := endpoints.PathValue(ctx, "case"); id != trainRandom {
				c, ok := catalog.FindCase(s, id)
				if !ok {
					return ephemeral(embed.UnknownComponent), nil
				}
				chosen = c.ID
			}
			if in.User.ID != owner {
				return ephemeral(embed.TrainNotYours), nil
			}
			if err := endpoints.Defer(ctx); err != nil {
				return nil, err
			}
			msg, err := TrainView(ctx, uc, s, owner, chosen)
			return &discord.InteractionCallbackRequest{Type: discord.CallbackUpdateMessage, Data: &msg}, err
		}},
	}
}
