package discord

import (
	"context"

	"github.com/bwmarrin/discordgo"

	"github.com/plexusone/omnichat/provider"
)

// allowedGuild reports whether an event from guildID should be processed
// (RMI-OMNIAGENT-015): when the provider is configured with a specific
// GuildID, events from any *other* guild are dropped, scoping the bot to
// a single server. An empty guildID — a DM, which has no guild at all —
// always passes: DMs aren't "from a different guild," they're from no
// guild, and a single-server-scoped bot deployment still expects DMs to
// work (this mirrors the same single-operator assumption omniagent's own
// personal mode makes elsewhere). A provider with no GuildID configured
// (p.guildID == "") enforces nothing, preserving prior behavior for
// multi-guild bots.
func (p *Provider) allowedGuild(guildID string) bool {
	return p.guildID == "" || guildID == "" || guildID == p.guildID
}

// emitEvent forwards a mapped event to p.eventHandler, if one is
// registered. Centralizes the nil check and error logging shared by
// every event handler below.
func (p *Provider) emitEvent(eventType string, event provider.Event) {
	if p.eventHandler == nil {
		return
	}
	if err := p.eventHandler(context.Background(), event); err != nil {
		p.logger.Error("event handler error", "event", eventType, "error", err)
	}
}

// registerEventHandlers wires the message-edited/deleted/reaction
// handlers (RMI-OMNIAGENT-015) — split from Connect's inline
// MessageCreate handler purely to keep that function from growing
// unwieldy as more event types are added.
func (p *Provider) registerEventHandlers() {
	p.session.AddHandler(func(s *discordgo.Session, m *discordgo.MessageUpdate) {
		if !p.allowedGuild(m.GuildID) {
			return
		}
		p.emitEvent(string(provider.EventTypeMessageEdited), provider.Event{
			Type:         provider.EventTypeMessageEdited,
			ProviderName: "discord",
			ChatID:       m.ChannelID,
			Data: map[string]any{
				"message_id": m.ID,
				"guild_id":   m.GuildID,
				"content":    m.Content,
			},
			Timestamp: m.Timestamp,
		})
	})

	p.session.AddHandler(func(s *discordgo.Session, m *discordgo.MessageDelete) {
		if !p.allowedGuild(m.GuildID) {
			return
		}
		p.emitEvent(string(provider.EventTypeMessageDeleted), provider.Event{
			Type:         provider.EventTypeMessageDeleted,
			ProviderName: "discord",
			ChatID:       m.ChannelID,
			Data: map[string]any{
				"message_id": m.ID,
				"guild_id":   m.GuildID,
			},
		})
	})

	p.session.AddHandler(func(s *discordgo.Session, r *discordgo.MessageReactionAdd) {
		if !p.allowedGuild(r.GuildID) {
			return
		}
		p.emitEvent(string(provider.EventTypeReaction), reactionEvent(r.MessageReaction, true))
	})

	p.session.AddHandler(func(s *discordgo.Session, r *discordgo.MessageReactionRemove) {
		if !p.allowedGuild(r.GuildID) {
			return
		}
		p.emitEvent(string(provider.EventTypeReaction), reactionEvent(r.MessageReaction, false))
	})
}

// reactionEvent builds the provider.Event common to reaction add/remove,
// mirroring the "added" bool field the WhatsApp provider's reaction
// events already use, for a consistent cross-provider reaction shape.
func reactionEvent(r *discordgo.MessageReaction, added bool) provider.Event {
	return provider.Event{
		Type:         provider.EventTypeReaction,
		ProviderName: "discord",
		ChatID:       r.ChannelID,
		Data: map[string]any{
			"message_id": r.MessageID,
			"guild_id":   r.GuildID,
			"user_id":    r.UserID,
			"emoji":      r.Emoji.APIName(),
			"added":      added,
		},
	}
}
