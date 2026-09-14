package discord

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bwmarrin/discordgo"
)

// WebhookHandler returns an http.Handler implementing Discord's HTTP
// Interactions Endpoint (RMI-OMNIAGENT-014): an alternative to gateway
// mode for receiving slash-command interactions over a webhook instead of
// a persistent WebSocket connection, verified via X-Signature-Ed25519 per
// Discord's documented scheme:
// https://discord.com/developers/docs/interactions/receiving-and-responding#security-and-authorization
//
// publicKeyHex is the application's public key (hex-encoded, from the
// Discord Developer Portal's General Information page — not the bot
// token, and not a per-command secret).
//
// Unlike gateway mode's handleInteraction, this handler owns the
// interaction's synchronous acknowledgement directly: Discord requires
// the HTTP response body itself to be the ack (type 1 PONG for Discord's
// own endpoint-verification ping sent when you first register this URL,
// type 4 ChannelMessageWithSource for a real command invocation) — there
// is no separate InteractionRespond REST call, unlike the gateway-mode
// path. The agent's actual reply is still routed through the same
// OnMessage handler and delivered asynchronously via the provider's
// normal Send path, exactly as in gateway mode; only the synchronous
// acknowledgment mechanics differ. This provider instance does not need
// an active gateway Connect()ion for this handler to work — Send still
// requires one (it posts through the same bot-token-authenticated REST
// session used everywhere else), so a fully webhook-only, gatewayless
// deployment needs Connect called without opening the WebSocket, which
// is a separate, larger change; today this is an additional ingestion
// path alongside gateway mode, not a full replacement for it.
func (p *Provider) WebhookHandler(publicKeyHex string) (http.Handler, error) {
	pubKey, err := hex.DecodeString(publicKeyHex)
	if err != nil {
		return nil, fmt.Errorf("decode discord public key: %w", err)
	}
	if len(pubKey) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("discord public key must be %d bytes, got %d", ed25519.PublicKeySize, len(pubKey))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !discordgo.VerifyInteraction(r, ed25519.PublicKey(pubKey)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		var interaction discordgo.Interaction
		if err := json.NewDecoder(r.Body).Decode(&interaction); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		switch interaction.Type {
		case discordgo.InteractionPing:
			// Required for Discord to accept this URL as the app's
			// Interactions Endpoint in the first place.
			writeInteractionResponse(w, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponsePong,
			})

		case discordgo.InteractionApplicationCommand:
			// RMI-OMNIAGENT-015: same guild scoping as the WebSocket path
			// (handleInteraction/MessageCreate). Discord still requires a
			// response either way — Ping/Pong aside, there is no "silently
			// drop" option over HTTP — so a disallowed guild still gets
			// acknowledged, just with a neutral message and no dispatch
			// into the agent pipeline.
			if !p.allowedGuild(interaction.GuildID) {
				writeInteractionResponse(w, &discordgo.InteractionResponse{
					Type: discordgo.InteractionResponseChannelMessageWithSource,
					Data: &discordgo.InteractionResponseData{Content: "This bot is not available in this server."},
				})
				return
			}

			data := interaction.ApplicationCommandData()
			content := formatCommandContent(data)

			writeInteractionResponse(w, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{Content: content},
			})

			if p.messageHandler != nil {
				msg := convertInteraction(&interaction, data.Name, content)
				// context.Background(), not r.Context(): the HTTP handler
				// is about to return (the response is already written
				// above), which would cancel r.Context() before an
				// asynchronous agent turn has a chance to finish.
				go func() {
					if err := p.messageHandler(context.Background(), msg); err != nil {
						p.logger.Error("webhook interaction message handler error", "command", data.Name, "error", err)
					}
				}()
			}

		default:
			// Component/autocomplete/modal interactions aren't handled by
			// this endpoint yet — acknowledge harmlessly rather than leave
			// Discord waiting for a response it will never get.
			w.WriteHeader(http.StatusOK)
		}
	}), nil
}

// writeInteractionResponse writes resp as the interaction's JSON HTTP
// response body. Errors from Encode are deliberately not surfaced to the
// caller: the status/headers are already committed by this point (the
// caller has no way to change the response further), so there is nothing
// actionable to do beyond what json.NewEncoder itself already attempted.
func writeInteractionResponse(w http.ResponseWriter, resp *discordgo.InteractionResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}
