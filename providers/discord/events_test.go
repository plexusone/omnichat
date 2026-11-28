package discord

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestAllowedGuild(t *testing.T) {
	tests := []struct {
		name            string
		configuredGuild string
		eventGuild      string
		want            bool
	}{
		{"no guild configured allows everything", "", "some-guild", true},
		{"no guild configured allows DM", "", "", true},
		{"matching guild allowed", "guild-1", "guild-1", true},
		{"DM always allowed even when scoped", "guild-1", "", true},
		{"different guild dropped", "guild-1", "guild-2", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Provider{guildID: tt.configuredGuild}
			if got := p.allowedGuild(tt.eventGuild); got != tt.want {
				t.Errorf("allowedGuild(%q) with configured guildID=%q = %v, want %v", tt.eventGuild, tt.configuredGuild, got, tt.want)
			}
		})
	}
}

func TestReactionEvent(t *testing.T) {
	r := &discordgo.MessageReaction{
		UserID:    "u1",
		MessageID: "m1",
		ChannelID: "c1",
		GuildID:   "g1",
		Emoji:     discordgo.Emoji{Name: "👍"},
	}

	added := reactionEvent(r, true)
	if added.ChatID != "c1" || added.Data["message_id"] != "m1" || added.Data["user_id"] != "u1" {
		t.Errorf("reactionEvent(added) = %+v, missing expected fields", added)
	}
	if added.Data["added"] != true {
		t.Errorf("reactionEvent(true).Data[added] = %v, want true", added.Data["added"])
	}

	removed := reactionEvent(r, false)
	if removed.Data["added"] != false {
		t.Errorf("reactionEvent(false).Data[added] = %v, want false", removed.Data["added"])
	}
}
