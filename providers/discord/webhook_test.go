package discord

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/plexusone/omnichat/provider"
)

// signedRequest builds an httptest request carrying a valid
// X-Signature-Ed25519/X-Signature-Timestamp pair for body, signed with
// privKey — mirrors discordgo's own VerifyInteraction test construction.
func signedRequest(t *testing.T, privKey ed25519.PrivateKey, body []byte) *http.Request {
	t.Helper()
	timestamp := "1700000000"

	var msg bytes.Buffer
	msg.WriteString(timestamp)
	msg.Write(body)
	sig := ed25519.Sign(privKey, msg.Bytes())

	req := httptest.NewRequest(http.MethodPost, "/discord/interactions", bytes.NewReader(body))
	req.Header.Set("X-Signature-Timestamp", timestamp)
	req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(sig))
	return req
}

func TestWebhookHandler_InvalidPublicKeyHex(t *testing.T) {
	p := &Provider{logger: slog.Default()}
	if _, err := p.WebhookHandler("not-hex!!"); err == nil {
		t.Error("WebhookHandler() = nil error, want error for invalid hex")
	}
}

func TestWebhookHandler_WrongLengthPublicKey(t *testing.T) {
	p := &Provider{logger: slog.Default()}
	if _, err := p.WebhookHandler(hex.EncodeToString([]byte("too-short"))); err == nil {
		t.Error("WebhookHandler() = nil error, want error for wrong-length key")
	}
}

func TestWebhookHandler_RejectsUnsignedRequest(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	p := &Provider{logger: slog.Default()}
	h, err := p.WebhookHandler(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/discord/interactions", bytes.NewReader([]byte("{}")))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 for an unsigned request", rec.Code)
	}
}

func TestWebhookHandler_RejectsWrongSignature(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	_, otherPriv, err := ed25519.GenerateKey(nil) // a different keypair
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	p := &Provider{logger: slog.Default()}
	h, err := p.WebhookHandler(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}

	req := signedRequest(t, otherPriv, []byte(`{"type":1}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 for a signature from the wrong key", rec.Code)
	}
}

func TestWebhookHandler_Ping(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	p := &Provider{logger: slog.Default()}
	h, err := p.WebhookHandler(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}

	body, _ := json.Marshal(map[string]any{"type": int(discordgo.InteractionPing)})
	req := signedRequest(t, priv, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp discordgo.InteractionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Type != discordgo.InteractionResponsePong {
		t.Errorf("response type = %d, want PONG (%d)", resp.Type, discordgo.InteractionResponsePong)
	}
}

func TestWebhookHandler_ApplicationCommand(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	received := make(chan provider.IncomingMessage, 1)
	p := &Provider{
		logger: slog.Default(),
		messageHandler: func(ctx context.Context, msg provider.IncomingMessage) error {
			received <- msg
			return nil
		},
	}
	h, err := p.WebhookHandler(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}

	interaction := discordgo.Interaction{
		ID:        "int-1",
		ChannelID: "chan-1",
		Type:      discordgo.InteractionApplicationCommand,
		User:      &discordgo.User{ID: "u1", Username: "alice"},
		Data: discordgo.ApplicationCommandInteractionData{
			Name: "ask",
			Options: []*discordgo.ApplicationCommandInteractionDataOption{
				{Name: "message", Type: discordgo.ApplicationCommandOptionString, Value: "hi there"},
			},
		},
	}
	body, err := json.Marshal(interaction)
	if err != nil {
		t.Fatalf("marshal interaction: %v", err)
	}

	req := signedRequest(t, priv, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp discordgo.InteractionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Type != discordgo.InteractionResponseChannelMessageWithSource {
		t.Errorf("response type = %d, want ChannelMessageWithSource (%d)", resp.Type, discordgo.InteractionResponseChannelMessageWithSource)
	}
	if resp.Data == nil || resp.Data.Content != "hi there" {
		t.Errorf("response data = %+v, want Content=%q", resp.Data, "hi there")
	}

	select {
	case msg := <-received:
		if msg.Content != "hi there" || msg.ChatID != "chan-1" || msg.SenderID != "u1" {
			t.Errorf("dispatched message = %+v, want Content=hi there ChatID=chan-1 SenderID=u1", msg)
		}
	case <-time.After(time.Second):
		t.Error("messageHandler was never called")
	}
}

func TestWebhookHandler_UnhandledInteractionType(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	p := &Provider{logger: slog.Default()}
	h, err := p.WebhookHandler(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}

	// InteractionMessageComponent (3) — not handled, must still ack 200
	// rather than leave Discord waiting. "data" must be present (even
	// empty): Interaction.UnmarshalJSON unmarshals it into a
	// type-specific struct based on "type", and a missing "data" field
	// fails that step before reaching the switch this test exercises.
	body, _ := json.Marshal(map[string]any{"type": 3, "data": map[string]any{}})
	req := signedRequest(t, priv, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 for an unhandled-but-acknowledged interaction type", rec.Code)
	}
}

func TestWebhookHandler_GuildScoping(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	var dispatched bool
	p := &Provider{
		logger:  slog.Default(),
		guildID: "allowed-guild",
		messageHandler: func(ctx context.Context, msg provider.IncomingMessage) error {
			dispatched = true
			return nil
		},
	}
	h, err := p.WebhookHandler(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}

	interaction := discordgo.Interaction{
		ID:        "int-1",
		ChannelID: "chan-1",
		GuildID:   "other-guild",
		Type:      discordgo.InteractionApplicationCommand,
		Member:    &discordgo.Member{User: &discordgo.User{ID: "u1"}},
		Data:      discordgo.ApplicationCommandInteractionData{Name: "ask"},
	}
	body, err := json.Marshal(interaction)
	if err != nil {
		t.Fatalf("marshal interaction: %v", err)
	}

	req := signedRequest(t, priv, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (still acknowledged even when disallowed)", rec.Code)
	}
	if dispatched {
		t.Error("messageHandler was dispatched for a disallowed guild, want it skipped")
	}

	var resp discordgo.InteractionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Data == nil || resp.Data.Content == "" {
		t.Error("expected a non-empty neutral acknowledgement content")
	}
}
