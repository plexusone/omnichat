package discord

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/plexusone/omnichat/provider"
)

// registerCommands overwrites the bot's slash commands with p.commands.
// Called once from Connect after the session is open (application ID is
// only known once the session identifies — it's the bot's own user ID).
//
// Registration is guild-scoped (instant propagation, seconds) when
// p.guildID is set, and global (up to ~1 hour to propagate to all
// clients) otherwise — the same guild-vs-global tradeoff the Discord API
// itself makes; there is no way to get instant global propagation.
// ApplicationCommandBulkOverwrite replaces the entire existing command
// set for the given scope, so it is safe to call on every Connect.
func (p *Provider) registerCommands() error {
	if len(p.commands) == 0 {
		return nil
	}
	appID := p.session.State.User.ID
	if _, err := p.session.ApplicationCommandBulkOverwrite(appID, p.guildID, p.commands); err != nil {
		return fmt.Errorf("register application commands: %w", err)
	}
	return nil
}

// handleInteraction is the InteractionCreate handler. Only application
// (slash) commands are handled here — other interaction types (message
// components, autocomplete, modals) are a separate feature.
//
// A slash-command interaction is acknowledged immediately with a
// lightweight, visible response (Discord requires some response within 3
// seconds, and an agent turn routinely takes much longer than that).
// The actual reply is then delivered asynchronously through the normal
// message pipeline — the same OnMessage handler and Send/channelID path
// used for regular text messages — rather than through the interaction's
// own followup-webhook mechanism. This deliberately keeps slash commands
// as just another way to reach the same conversational pipeline, instead
// of requiring provider-agnostic callers to learn a second,
// interaction-specific reply mechanism.
func (p *Provider) handleInteraction(s *discordgo.Session, ic *discordgo.InteractionCreate) {
	if ic.Type != discordgo.InteractionApplicationCommand {
		return
	}

	// RMI-OMNIAGENT-015: same guild scoping as the message handler.
	if !p.allowedGuild(ic.GuildID) {
		return
	}

	// Extracted once: ApplicationCommandData() panics unless Type ==
	// InteractionApplicationCommand, which the check above guarantees
	// here but not in convertInteraction taken in isolation — pass the
	// already-validated data down rather than re-deriving it there.
	data := ic.ApplicationCommandData()
	content := formatCommandContent(data)

	ackErr := s.InteractionRespond(ic.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: content,
		},
	})
	if ackErr != nil {
		p.logger.Error("interaction ack failed", "command", data.Name, "error", ackErr)
		return
	}

	if p.messageHandler == nil {
		return
	}
	msg := convertInteraction(ic.Interaction, data.Name, content)
	if err := p.messageHandler(context.Background(), msg); err != nil {
		p.logger.Error("interaction message handler error", "command", data.Name, "error", err)
	}
}

// formatCommandContent flattens a slash command invocation into plain
// text content, so it can be routed through the same OnMessage pipeline
// as a regular text message. A single string option's value is used
// as-is (the common case: a command like "/ask message:<text>" should
// read as if the user had just typed <text>). Multiple or non-string
// options are rendered as "name: value" pairs so no information about
// the invocation is silently dropped.
func formatCommandContent(data discordgo.ApplicationCommandInteractionData) string {
	if len(data.Options) == 1 && data.Options[0].Type == discordgo.ApplicationCommandOptionString {
		return data.Options[0].StringValue()
	}
	if len(data.Options) == 0 {
		return "/" + data.Name
	}
	parts := make([]string, 0, len(data.Options))
	for _, opt := range data.Options {
		parts = append(parts, fmt.Sprintf("%s: %v", opt.Name, opt.Value))
	}
	return "/" + data.Name + " " + strings.Join(parts, ", ")
}

// convertInteraction converts a slash-command interaction into an
// IncomingMessage, mirroring convertIncoming's chat-type/sender logic.
// commandName and content are passed in already-extracted rather than
// re-derived from i.ApplicationCommandData() here, since that call
// panics unless i.Type == InteractionApplicationCommand — a precondition
// this function has no way to enforce on its own.
func convertInteraction(i *discordgo.Interaction, commandName, content string) provider.IncomingMessage {
	chatType := provider.ChatTypeGroup
	if i.GuildID == "" {
		chatType = provider.ChatTypeDM
	}

	senderID, senderName := interactionSender(i)

	return provider.IncomingMessage{
		ID:           i.ID,
		ProviderName: "discord",
		ChatID:       i.ChannelID,
		ChatType:     chatType,
		SenderID:     senderID,
		SenderName:   senderName,
		Content:      content,
		Metadata: map[string]any{
			"guild_id":       i.GuildID,
			"interaction":    true,
			"interaction_id": i.ID,
			"application_id": i.AppID,
			"command_name":   commandName,
		},
	}
}

// interactionSender returns the invoking user's ID and username. Member
// is populated for guild invocations, User for DM invocations — never
// both (see Interaction.Member/User doc comments in discordgo).
func interactionSender(i *discordgo.Interaction) (id, name string) {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID, i.Member.User.Username
	}
	if i.User != nil {
		return i.User.ID, i.User.Username
	}
	return "", ""
}
