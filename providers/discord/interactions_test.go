package discord

import (
	"testing"

	"github.com/bwmarrin/discordgo"

	"github.com/plexusone/omnichat/provider"
)

func TestFormatCommandContent_SingleStringOption(t *testing.T) {
	data := discordgo.ApplicationCommandInteractionData{
		Name: "ask",
		Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "message", Type: discordgo.ApplicationCommandOptionString, Value: "what's the weather?"},
		},
	}
	if got := formatCommandContent(data); got != "what's the weather?" {
		t.Errorf("formatCommandContent() = %q, want the option value verbatim", got)
	}
}

func TestFormatCommandContent_NoOptions(t *testing.T) {
	data := discordgo.ApplicationCommandInteractionData{Name: "status"}
	if got := formatCommandContent(data); got != "/status" {
		t.Errorf("formatCommandContent() = %q, want /status", got)
	}
}

func TestFormatCommandContent_MultipleOptions(t *testing.T) {
	data := discordgo.ApplicationCommandInteractionData{
		Name: "remind",
		Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "text", Type: discordgo.ApplicationCommandOptionString, Value: "stand up"},
			{Name: "minutes", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(10)},
		},
	}
	want := "/remind text: stand up, minutes: 10"
	if got := formatCommandContent(data); got != want {
		t.Errorf("formatCommandContent() = %q, want %q", got, want)
	}
}

func TestFormatCommandContent_SingleNonStringOption(t *testing.T) {
	// A lone non-string option must not take the "use value verbatim"
	// shortcut (that path is specifically for string options) — it should
	// fall through to the name:value rendering.
	data := discordgo.ApplicationCommandInteractionData{
		Name: "roll",
		Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "sides", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(20)},
		},
	}
	want := "/roll sides: 20"
	if got := formatCommandContent(data); got != want {
		t.Errorf("formatCommandContent() = %q, want %q", got, want)
	}
}

func TestInteractionSender_Guild(t *testing.T) {
	i := &discordgo.Interaction{
		Member: &discordgo.Member{User: &discordgo.User{ID: "u1", Username: "alice"}},
	}
	id, name := interactionSender(i)
	if id != "u1" || name != "alice" {
		t.Errorf("interactionSender() = (%q, %q), want (u1, alice)", id, name)
	}
}

func TestInteractionSender_DM(t *testing.T) {
	i := &discordgo.Interaction{
		User: &discordgo.User{ID: "u2", Username: "bob"},
	}
	id, name := interactionSender(i)
	if id != "u2" || name != "bob" {
		t.Errorf("interactionSender() = (%q, %q), want (u2, bob)", id, name)
	}
}

func TestInteractionSender_Neither(t *testing.T) {
	id, name := interactionSender(&discordgo.Interaction{})
	if id != "" || name != "" {
		t.Errorf("interactionSender() = (%q, %q), want empty strings", id, name)
	}
}

func TestConvertInteraction_Guild(t *testing.T) {
	i := &discordgo.Interaction{
		ID:        "int-1",
		AppID:     "app-1",
		GuildID:   "guild-1",
		ChannelID: "chan-1",
		Member:    &discordgo.Member{User: &discordgo.User{ID: "u1", Username: "alice"}},
		Data:      discordgo.ApplicationCommandInteractionData{Name: "ask"},
	}
	msg := convertInteraction(i, "ask", "hello")

	if msg.ChatID != "chan-1" || msg.SenderID != "u1" || msg.Content != "hello" {
		t.Errorf("convertInteraction() = %+v, want ChatID=chan-1 SenderID=u1 Content=hello", msg)
	}
	if msg.ChatType != provider.ChatTypeGroup {
		t.Errorf("ChatType = %v, want group for a guild interaction", msg.ChatType)
	}
	if msg.Metadata["command_name"] != "ask" {
		t.Errorf("Metadata[command_name] = %v, want ask", msg.Metadata["command_name"])
	}
}

func TestConvertInteraction_DM(t *testing.T) {
	i := &discordgo.Interaction{
		ID:        "int-2",
		ChannelID: "chan-2",
		User:      &discordgo.User{ID: "u2", Username: "bob"},
		Data:      discordgo.ApplicationCommandInteractionData{Name: "status"},
	}
	msg := convertInteraction(i, "status", "/status")

	if msg.ChatType != provider.ChatTypeDM {
		t.Errorf("ChatType = %v, want DM for an interaction with no GuildID", msg.ChatType)
	}
	if msg.SenderID != "u2" || msg.SenderName != "bob" {
		t.Errorf("convertInteraction() sender = (%q, %q), want (u2, bob)", msg.SenderID, msg.SenderName)
	}
}
