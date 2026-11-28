# Discord

The Discord provider uses [discordgo](https://github.com/bwmarrin/discordgo) to connect to Discord's Gateway API.

## Installation

```bash
go get github.com/plexusone/omnichat/providers/discord
```

## Configuration

```go
import "github.com/plexusone/omnichat/providers/discord"

p, err := discord.New(discord.Config{
    Token:   "Bot MTIzNDU2Nzg5...",  // Bot token (with "Bot " prefix)
    GuildID: "123456789012345678",   // Optional: limit to one server
    Logger:  slog.Default(),
})
```

### Config Options

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `Token` | `string` | Yes | Discord bot token |
| `GuildID` | `string` | No | Handle messages and commands from this guild only; DMs always pass |
| `Logger` | `*slog.Logger` | No | Logger instance |
| `Voice` | `*VoiceConfig` | No | Voice channel configuration |
| `Commands` | `[]*discordgo.ApplicationCommand` | No | Slash commands to register on `Connect` |
| `MaxMediaBytes` | `int64` | No | Largest image, audio or voice attachment downloaded into `Media.Data` (default 20 MB; negative downloads none) |

## Getting a Bot Token

1. Go to [Discord Developer Portal](https://discord.com/developers/applications)
2. Click **New Application**
3. Go to **Bot** section
4. Click **Reset Token** to generate a new token
5. Enable required **Privileged Gateway Intents**:
   - Message Content Intent (to read message text)
   - Server Members Intent (optional, for member events)

## Bot Permissions

Your bot needs these permissions:

- **Send Messages** - To send responses
- **Read Message History** - To read messages
- **Attach Files** - To send media

Generate an invite URL:

1. Go to **OAuth2 > URL Generator**
2. Select scopes: `bot`, `applications.commands`
3. Select permissions needed
4. Use the generated URL to invite the bot

## Usage

### Basic Setup

```go
package main

import (
    "context"
    "log/slog"
    "os"

    "github.com/plexusone/omnichat/provider"
    "github.com/plexusone/omnichat/providers/discord"
)

func main() {
    logger := slog.Default()

    p, err := discord.New(discord.Config{
        Token:  os.Getenv("DISCORD_TOKEN"),
        Logger: logger,
    })
    if err != nil {
        panic(err)
    }

    router := provider.NewRouter(logger)
    router.Register(p)

    router.OnMessage(provider.All(), func(ctx context.Context, msg provider.IncomingMessage) error {
        return router.Send(ctx, "discord", msg.ChatID, provider.OutgoingMessage{
            Content: "Hello from Discord!",
        })
    })

    ctx := context.Background()
    router.ConnectAll(ctx)
    defer router.DisconnectAll(ctx)

    select {}
}
```

### Sending Media

```go
// Send an image
router.Send(ctx, "discord", channelID, provider.OutgoingMessage{
    Content: "Check out this image!",
    Media: []provider.Media{{
        Type:     provider.MediaTypeImage,
        URL:      "https://example.com/image.png",
        Filename: "image.png",
    }},
})

// Send a file
router.Send(ctx, "discord", channelID, provider.OutgoingMessage{
    Media: []provider.Media{{
        Type:     provider.MediaTypeDocument,
        Data:     fileBytes,
        Filename: "document.pdf",
        MimeType: "application/pdf",
    }},
})
```

Media with `Data` is sent as a file attachment, which Discord previews for
images, video and audio. An image given only by `URL` becomes an embed,
with `Caption` as its description. Other media given only by `URL` is
appended to the message text, and Discord unfurls the link.

Received attachments arrive in `IncomingMessage.Media` with their URL,
filename, MIME type and a media type taken from the MIME type. The audio of
a Discord voice message is `MediaTypeVoice`. The provider downloads images,
audio and voice messages up to `MaxMediaBytes` into `Data`, so handlers
such as `ProcessWithVoice` can transcribe them; other attachments, and any
that fail to download, keep their URL only.

### Slash Commands

Commands in `Config.Commands` are registered when the provider connects:
in the guild when `GuildID` is set, which takes effect at once, or
globally, which can take up to an hour. A failed registration is logged
and the provider stays connected.

```go
p, err := discord.New(discord.Config{
    Token:   os.Getenv("DISCORD_TOKEN"),
    GuildID: os.Getenv("DISCORD_GUILD_ID"),
    Commands: []*discordgo.ApplicationCommand{{
        Name:        "ask",
        Description: "Ask the bot a question",
        Options: []*discordgo.ApplicationCommandOption{{
            Type:        discordgo.ApplicationCommandOptionString,
            Name:        "message",
            Description: "Your question",
            Required:    true,
        }},
    }},
})
```

An invocation is acknowledged at once, since Discord expects a response
within 3 seconds, and then reaches the same `OnMessage` handlers as a text
message. A single string option becomes the message content as written, so
`/ask message:hello` reads as `hello`; other options become `name: value`
pairs.

### HTTP Interactions Endpoint

Instead of receiving commands over the gateway, Discord can POST them to a
URL. `WebhookHandler` serves that endpoint, verifying each request's
Ed25519 signature with the application's public key (Developer Portal,
**General Information**):

```go
h, err := p.WebhookHandler(os.Getenv("DISCORD_PUBLIC_KEY"))
if err != nil {
    return err
}
http.Handle("/discord/interactions", h)
```

Set the URL as the application's **Interactions Endpoint URL**. The
handler answers Discord's verification ping and acknowledges each command,
then dispatches it to `OnMessage`. Replies still go through `Send`, which
uses the bot's gateway session, so the provider must still be connected.

### Message Events

Edits, deletions and reactions arrive as provider events
(`EventTypeMessageEdited`, `EventTypeMessageDeleted`, `EventTypeReaction`)
through `OnEvent`, not as messages. They need the message reaction gateway
intents, which the provider requests.

### Reply to Messages

```go
router.OnMessage(provider.All(), func(ctx context.Context, msg provider.IncomingMessage) error {
    return router.Send(ctx, "discord", msg.ChatID, provider.OutgoingMessage{
        Content: "This is a reply!",
        ReplyTo: msg.ID,  // Reply to the original message
    })
})
```

## Message Mapping

| Discord | OmniChat |
|---------|----------|
| Channel ID | `ChatID` |
| Message ID | `ID` |
| Author ID | `SenderID` |
| Author Username | `SenderName` |
| Content | `Content` |
| Referenced Message | `ReplyTo` |
| Attachments | `Media` |
| DM Channel | `IsDM = true` |

## Filtering Messages

```go
// Only handle messages from specific guild
router.OnMessage(provider.FromProviders("discord"), func(ctx context.Context, msg provider.IncomingMessage) error {
    // Discord-specific handling
    return nil
})

// Only DMs
router.OnMessage(provider.DMOnly(), handler)

// Only guild channels
router.OnMessage(provider.GroupOnly(), handler)
```

## Environment Variables

```bash
DISCORD_TOKEN=your_discord_bot_token_here
```

## Troubleshooting

### Bot not receiving messages

1. Ensure **Message Content Intent** is enabled in Developer Portal
2. Verify bot has **Read Message History** permission
3. Check that the bot is in the channel

### Permission errors

1. Re-invite the bot with correct permissions
2. Check channel-specific permission overrides

### Rate limiting

Discord rate limits are handled automatically by discordgo. For high-volume bots, consider implementing message queuing.

## Voice Channels

The Discord provider supports joining and managing voice channels.

### Voice Configuration

```go
p, err := discord.New(discord.Config{
    Token:  os.Getenv("DISCORD_TOKEN"),
    Logger: logger,
    Voice: &discord.VoiceConfig{
        // Only allow specific channels
        ChannelAllowlist: []string{"123456789", "987654321"},

        // Block specific channels
        ChannelBlocklist: []string{"111111111"},

        // Auto-follow these users into voice
        FollowUsers: []string{"user_id_1", "user_id_2"},

        // Leave when channel becomes empty
        AutoLeaveEmpty: true,
        AutoLeaveTimeout: 5 * time.Minute,
    },
})
```

### Voice Config Options

| Field | Type | Description |
|-------|------|-------------|
| `ChannelAllowlist` | `[]string` | Only join these channel IDs (empty = all allowed) |
| `ChannelBlocklist` | `[]string` | Never join these channel IDs |
| `FollowUsers` | `[]string` | Auto-join when these users join voice |
| `AutoLeaveEmpty` | `bool` | Leave when channel becomes empty |
| `AutoLeaveTimeout` | `time.Duration` | Wait time before auto-leaving (default: 5min) |

### Joining Voice Channels

```go
// Get the voice manager
vm := p.Voice()

// Join a voice channel
err := vm.JoinChannel(ctx, guildID, channelID)

// Or use the shorthand
err := p.JoinVoice(ctx, guildID, channelID)

// Leave voice
err := p.LeaveVoice(guildID)
```

### Voice Events

```go
router.OnEvent(func(ctx context.Context, evt provider.Event) error {
    switch evt.Type {
    case provider.EventTypeVoiceJoin:
        userID := evt.Data["user_id"].(string)
        channelID := evt.Data["new_channel_id"].(string)
        log.Printf("User %s joined voice channel %s", userID, channelID)

    case provider.EventTypeVoiceLeave:
        userID := evt.Data["user_id"].(string)
        log.Printf("User %s left voice", userID)

    case provider.EventTypeVoiceMove:
        userID := evt.Data["user_id"].(string)
        from := evt.Data["old_channel_id"].(string)
        to := evt.Data["new_channel_id"].(string)
        log.Printf("User %s moved from %s to %s", userID, from, to)

    case provider.EventTypeVoiceSpeaker:
        userID := evt.Data["user_id"].(string)
        speaking := evt.Data["speaking"].(bool)
        log.Printf("User %s speaking: %v", userID, speaking)
    }
    return nil
})
```

### Sending Audio

```go
// Get voice connection
conn := vm.GetConnection(guildID)
if conn == nil {
    return fmt.Errorf("not connected to voice")
}

// Send Opus-encoded audio
err := conn.SendAudio(opusData)

// Stream audio from a reader
err := conn.StreamAudio(ctx, audioReader, frameSize)
```

### Receiving Audio

```go
conn := vm.GetConnection(guildID)

// Get the audio receive channel
audioChan := conn.ReceiveAudio()

for packet := range audioChan {
    // packet.Opus contains Opus-encoded audio
    // packet.SSRC identifies the speaker
    processAudio(packet)
}
```

### Voice State Tracking

```go
// Get a user's voice state
state := vm.GetVoiceState(userID)
if state != nil {
    fmt.Printf("User is in channel %s, muted: %v\n",
        state.ChannelID, state.Muted)
}

// Get all users in a channel
users := vm.GetChannelUsers(channelID)

// Check if connected to a guild
if vm.IsConnected(guildID) {
    // Already in voice
}
```

### Voice Bot Permissions

For voice features, your bot needs additional permissions:

- **Connect** - To join voice channels
- **Speak** - To transmit audio
- **Use Voice Activity** - For voice activity detection

## Next Steps

- [Telegram](telegram.md) - Add Telegram support
- [Router](../reference/router.md) - Advanced routing patterns
