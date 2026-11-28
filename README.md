# OmniChat

[![Go CI][go-ci-svg]][go-ci-url]
[![Go Lint][go-lint-svg]][go-lint-url]
[![Go SAST][go-sast-svg]][go-sast-url]
[![Docs][docs-godoc-svg]][docs-godoc-url]
[![Docs][docs-mkdoc-svg]][docs-mkdoc-url]
[![Visualization][viz-svg]][viz-url]
[![License][license-svg]][license-url]

 [go-ci-svg]: https://github.com/plexusone/omnichat/actions/workflows/go-ci.yaml/badge.svg?branch=main
 [go-ci-url]: https://github.com/plexusone/omnichat/actions/workflows/go-ci.yaml
 [go-lint-svg]: https://github.com/plexusone/omnichat/actions/workflows/go-lint.yaml/badge.svg?branch=main
 [go-lint-url]: https://github.com/plexusone/omnichat/actions/workflows/go-lint.yaml
 [go-sast-svg]: https://github.com/plexusone/omnichat/actions/workflows/go-sast-codeql.yaml/badge.svg?branch=main
 [go-sast-url]: https://github.com/plexusone/omnichat/actions/workflows/go-sast-codeql.yaml
 [docs-godoc-svg]: https://pkg.go.dev/badge/github.com/plexusone/omnichat
 [docs-godoc-url]: https://pkg.go.dev/github.com/plexusone/omnichat
 [docs-mkdoc-svg]: https://img.shields.io/badge/Go-dev%20guide-blue.svg
 [docs-mkdoc-url]: https://plexusone.dev/omnichat
 [viz-svg]: https://img.shields.io/badge/Go-visualizaton-blue.svg
 [viz-url]: https://mango-dune-07a8b7110.1.azurestaticapps.net/?repo=plexusone%2Fomnichat
 [loc-svg]: https://tokei.rs/b1/github/plexusone/omnichat
 [repo-url]: https://github.com/plexusone/omnichat
 [license-svg]: https://img.shields.io/badge/license-MIT-blue.svg
 [license-url]: https://github.com/plexusone/omnichat/blob/main/LICENSE

A Go library providing a unified interface for messaging platforms.

## Features

- 🔌 **Unified Interface** - Single API for multiple messaging platforms
- 🔀 **Message Router** - Pattern-based routing with filters (`All`, `DMOnly`, `GroupOnly`, `FromProviders`)
- 🎤 **Voice Support** - Transcription/synthesis for voice messages, Discord voice channels
- 📎 **Media Handling** - Send and receive images, documents, audio, and video
- ⌨️ **Interactive UI** - Telegram inline keyboards, Web App buttons
- 📢 **Newsletters** - WhatsApp Channel/Newsletter support with reactions
- 🧪 **Mock Provider** - Built-in testing support with message simulation
- 🔔 **Notices** - Post alerts to a Slack or Discord incoming webhook with no bot or connection (`notify`)

## Providers

| Provider | Package | Features |
|----------|---------|----------|
| Discord | `providers/discord` | Guilds, DMs, threads, media, voice channels, slash commands, HTTP interactions endpoint |
| Telegram | `providers/telegram` | Groups, channels, inline keyboards, Web App, media |
| WhatsApp | `providers/whatsapp` | QR auth, voice notes, newsletters, reactions, media |
| Slack | `providers/slack` | Socket Mode, channels, threads, unfurl controls |
| Gmail | `providers/email/gmail` | OAuth2, HTML/Markdown email |
| IRC | `providers/irc` | TLS, NickServ auth, multi-channel |
| Twilio | `providers/twilio` | SMS/MMS/RCS messaging, webhooks, media attachments |

## Installation

```bash
go get github.com/plexusone/omnichat
```

## Quick Start

```go
package main

import (
    "context"
    "log/slog"
    "os"

    "github.com/plexusone/omnichat/provider"
    "github.com/plexusone/omnichat/providers/discord"
    "github.com/plexusone/omnichat/providers/telegram"
)

func main() {
    logger := slog.Default()
    router := provider.NewRouter(logger)

    // Register Discord provider
    discordProvider, _ := discord.New(discord.Config{
        Token:  os.Getenv("DISCORD_TOKEN"),
        Logger: logger,
    })
    router.Register(discordProvider)

    // Register Telegram provider
    telegramProvider, _ := telegram.New(telegram.Config{
        Token:  os.Getenv("TELEGRAM_TOKEN"),
        Logger: logger,
    })
    router.Register(telegramProvider)

    // Handle all messages
    router.OnMessage(provider.All(), func(ctx context.Context, msg provider.IncomingMessage) error {
        // Echo the message back
        return router.Send(ctx, msg.ProviderName, msg.ChatID, provider.OutgoingMessage{
            Content: "Echo: " + msg.Content,
        })
    })

    // Connect and run
    ctx := context.Background()
    router.ConnectAll(ctx)
    defer router.DisconnectAll(ctx)

    // Keep running...
    select {}
}
```

## Providers

### Discord

```go
import "github.com/plexusone/omnichat/providers/discord"

p, err := discord.New(discord.Config{
    Token:   "bot-token",
    GuildID: "optional-guild-id",
    Logger:  slog.Default(),
    Voice: &discord.VoiceConfig{  // Optional voice support
        AutoLeaveEmpty: true,
    },
})

// Join voice channel
p.JoinVoice(ctx, guildID, channelID)
```

### Telegram

```go
import "github.com/plexusone/omnichat/providers/telegram"

p, err := telegram.New(telegram.Config{
    Token:  "bot-token",
    Logger: slog.Default(),
})
```

### WhatsApp

```go
import "github.com/plexusone/omnichat/providers/whatsapp"

p, err := whatsapp.New(whatsapp.Config{
    DBPath: "whatsapp.db",  // Session storage
    Logger: slog.Default(),
    QRCallback: func(qr string) {
        // Display QR code for authentication
        fmt.Println("Scan this QR code:", qr)
    },
})
```

### IRC

```go
import "github.com/plexusone/omnichat/providers/irc"

p, err := irc.New(irc.Config{
    Server:   "irc.libera.chat:6697",
    Nick:     "mybot",
    Password: os.Getenv("IRC_PASSWORD"), // NickServ password
    Channels: []string{"#mychannel"},
    UseTLS:   true,
    Logger:   slog.Default(),
})
```

### Twilio

```go
import (
    "github.com/plexusone/omnichat/provider"
    "github.com/plexusone/omnichat/providers/twilio"
)

p, err := twilio.New(twilio.Config{
    AccountSID:          os.Getenv("TWILIO_ACCOUNT_SID"),
    AuthToken:           os.Getenv("TWILIO_AUTH_TOKEN"),
    PhoneNumber:         os.Getenv("TWILIO_PHONE_NUMBER"),         // Your Twilio number
    MessagingServiceSid: os.Getenv("TWILIO_MESSAGING_SERVICE_SID"), // Optional: for RCS
    Logger:              slog.Default(),
})

// Send SMS
p.Send(ctx, "+15559876543", provider.OutgoingMessage{
    Content: "Hello!",
})

// Send MMS with media
p.Send(ctx, "+15559876543", provider.OutgoingMessage{
    Content: "Check out this photo!",
    Media: []provider.Media{
        {Type: provider.MediaTypeImage, URL: "https://example.com/image.jpg"},
    },
})

// When MessagingServiceSid is set, messages use RCS with SMS/MMS fallback

// Handle incoming SMS/MMS via webhook
http.Handle("/sms", p.WebhookHandler())

// Access incoming media in message handler
p.OnMessage(func(ctx context.Context, msg provider.IncomingMessage) error {
    for _, media := range msg.Media {
        fmt.Printf("Received %s: %s\n", media.Type, media.URL)
    }
    return nil
})
```

## Router

The router manages multiple providers and routes messages:

```go
router := provider.NewRouter(logger)

// Register providers
router.Register(discordProvider)
router.Register(telegramProvider)

// Route patterns
router.OnMessage(provider.All(), handler)                    // All messages
router.OnMessage(provider.DMOnly(), handler)                 // DMs only
router.OnMessage(provider.GroupOnly(), handler)              // Groups only
router.OnMessage(provider.FromProviders("discord"), handler) // Discord only

// Send messages
router.Send(ctx, "discord", channelID, provider.OutgoingMessage{
    Content: "Hello!",
})

// Broadcast to multiple providers
router.Broadcast(ctx, map[string]string{
    "discord":  channelID,
    "telegram": chatID,
}, provider.OutgoingMessage{
    Content: "Hello everyone!",
})
```

## Voice Message Support

The router supports voice message processing via the `VoiceProcessor` interface:

```go
// VoiceProcessor handles voice transcription and synthesis
type VoiceProcessor interface {
    TranscribeAudio(ctx context.Context, audio []byte, mimeType string) (string, error)
    SynthesizeSpeech(ctx context.Context, text string) ([]byte, string, error)
    ResponseMode() string  // "auto", "always", "never"
}

// Use ProcessWithVoice for voice-enabled message handling
router.SetAgent(agent)
router.OnMessage(provider.All(), router.ProcessWithVoice(voiceProcessor))
```

Features:

- **Automatic transcription**: Voice messages are transcribed to text before processing
- **Voice responses**: Text responses are synthesized to voice notes
- **Smart URL handling**: Responses with URLs include both voice and text for clickable links
- **Response modes**: `auto` (voice reply to voice input), `always`, `never`

WhatsApp voice notes are automatically detected and handled:

```go
// Incoming voice messages have Media with Type = MediaTypeVoice
for _, media := range msg.Media {
    if media.Type == provider.MediaTypeVoice {
        // media.Data contains audio bytes
        // media.MimeType is typically "audio/ogg; codecs=opus"
    }
}

// Send voice notes with PTT (Push-to-Talk) flag
router.Send(ctx, "whatsapp", chatID, provider.OutgoingMessage{
    Media: []provider.Media{{
        Type:     provider.MediaTypeVoice,
        Data:     audioBytes,
        MimeType: "audio/ogg; codecs=opus",
    }},
})
```

## Notices

Package `notify` posts short notices, such as operational alerts, to an
incoming webhook. The URL is the whole configuration and decides the
service, so moving an alert from Slack to Discord changes only the URL:

```go
import "github.com/plexusone/omnichat/notify"

n, err := notify.NewWebhook(os.Getenv("ALERT_WEBHOOK_URL"))
if err != nil {
    return err
}
err = n.Notify(ctx, notify.Notice{
    Title:  "Sign-in mail halted",
    Text:   "The hourly budget was used up.",
    Fields: []notify.Field{{Name: "Sent", Value: "20 of 20"}},
    Level:  notify.LevelCritical,
})
```

| Host | Service |
|------|---------|
| `hooks.slack.com` | Slack incoming webhook |
| `discord.com/api/webhooks/…` | Discord channel webhook (mentions disabled) |
| anything else | generic JSON: `title`, `text`, `level`, `fields` |

A webhook URL is a credential, so keep it in the environment. Errors never
include it. See [Notices](https://plexusone.github.io/omnichat/reference/notify/).

## Testing

Use the mock provider for testing:

```go
import "github.com/plexusone/omnichat/provider/providertest"

mock := providertest.NewMockProvider("test")
router.Register(mock)

// Simulate incoming message
mock.SimulateMessage(ctx, provider.IncomingMessage{
    ChatID:  "123",
    Content: "Hello",
})

// Check sent messages
sent := mock.SentMessages()
```

## License

MIT
