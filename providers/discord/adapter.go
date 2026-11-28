// Package discord provides a Discord provider for omnichat.
package discord

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/plexusone/omnichat/provider"
)

// maxMessageLength is Discord's per-message limit, in characters (not bytes).
// Messages exceeding it are rejected by the API, so longer content is split
// across several messages.
const maxMessageLength = 2000

// Provider implements the Provider interface for Discord.
type Provider struct {
	session        *discordgo.Session
	token          string
	guildID        string
	logger         *slog.Logger
	messageHandler provider.MessageHandler
	eventHandler   provider.EventHandler

	// Voice support
	voiceManager *VoiceManager
	voiceConfig  *VoiceConfig

	// Slash commands (RMI-OMNIAGENT-013), registered on Connect.
	commands []*discordgo.ApplicationCommand

	// maxMediaBytes bounds a downloaded attachment; negative downloads
	// none.
	maxMediaBytes int64
	// httpClient downloads attachments.
	httpClient *http.Client
}

// Config configures the Discord provider.
type Config struct {
	Token   string
	GuildID string
	Logger  *slog.Logger

	// Voice configuration (optional)
	Voice *VoiceConfig

	// Commands are slash (application) commands to register on Connect.
	// Guild-scoped (instant propagation) when GuildID is set, global
	// (up to ~1 hour to propagate) otherwise. Invocations are routed
	// through the same OnMessage handler as regular text messages — see
	// handleInteraction's doc comment.
	Commands []*discordgo.ApplicationCommand

	// MaxMediaBytes bounds the image, audio and voice attachments the
	// provider downloads into IncomingMessage.Media's Data, so handlers
	// such as Router.ProcessWithVoice can use them. Larger attachments,
	// and other kinds, arrive with their URL only. Default:
	// DefaultMaxMediaBytes; negative downloads none.
	MaxMediaBytes int64
}

// New creates a new Discord provider.
func New(config Config) (*Provider, error) {
	if config.Token == "" {
		return nil, fmt.Errorf("discord token required")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}

	if config.MaxMediaBytes == 0 {
		config.MaxMediaBytes = DefaultMaxMediaBytes
	}

	return &Provider{
		token:         config.Token,
		guildID:       config.GuildID,
		logger:        config.Logger,
		voiceConfig:   config.Voice,
		commands:      config.Commands,
		maxMediaBytes: config.MaxMediaBytes,
		httpClient:    &http.Client{Timeout: mediaDownloadTimeout},
	}, nil
}

// Name returns the provider name.
func (p *Provider) Name() string {
	return "discord"
}

// Connect establishes connection to Discord.
func (p *Provider) Connect(ctx context.Context) error {
	session, err := discordgo.New("Bot " + p.token)
	if err != nil {
		return fmt.Errorf("create discord session: %w", err)
	}

	p.session = session

	// Set up message handler
	p.session.AddHandler(func(s *discordgo.Session, m *discordgo.MessageCreate) {
		// Ignore messages from the bot itself
		if m.Author.ID == s.State.User.ID {
			return
		}

		// RMI-OMNIAGENT-015: a configured GuildID scopes the bot to one
		// server — messages from any other guild are dropped. DMs
		// (m.GuildID == "") always pass; see allowedGuild's doc comment.
		if !p.allowedGuild(m.GuildID) {
			return
		}

		if p.messageHandler != nil {
			msg := p.convertIncoming(m)
			p.downloadMedia(ctx, msg.Media)
			if err := p.messageHandler(ctx, msg); err != nil {
				p.logger.Error("message handler error", "error", err)
			}
		}
	})

	// Message-edited/deleted/reaction events (RMI-OMNIAGENT-015).
	p.registerEventHandlers()

	// Set intents
	intents := discordgo.IntentsGuildMessages |
		discordgo.IntentsDirectMessages |
		discordgo.IntentsMessageContent |
		discordgo.IntentsGuildVoiceStates |
		discordgo.IntentsGuildMessageReactions |
		discordgo.IntentsDirectMessageReactions

	p.session.Identify.Intents = intents

	// Set up voice manager if configured
	if p.voiceConfig != nil {
		p.voiceManager = NewVoiceManager(p, *p.voiceConfig)
		p.voiceManager.RegisterHandlers(p.session)
	}

	// Slash commands (RMI-OMNIAGENT-013): interaction handler is
	// registered unconditionally (cheap, no-ops for bots with no
	// commands configured) so it's wired even if Commands is set after
	// New via a future SetCommands-style API.
	p.session.AddHandler(p.handleInteraction)

	// Open connection
	if err := p.session.Open(); err != nil {
		return fmt.Errorf("open discord session: %w", err)
	}

	if err := p.registerCommands(); err != nil {
		// Non-fatal: the bot is otherwise fully connected, and a partial
		// command-registration failure shouldn't take down the whole
		// provider — commands are additive functionality.
		p.logger.Error("slash command registration failed", "error", err)
	}

	p.logger.Info("discord bot connected", "user", p.session.State.User.Username)
	return nil
}

// Disconnect closes the Discord connection.
func (p *Provider) Disconnect(ctx context.Context) error {
	if p.session != nil {
		if err := p.session.Close(); err != nil {
			return fmt.Errorf("close discord session: %w", err)
		}
		p.logger.Info("discord bot disconnected")
	}
	return nil
}

// Send sends a message to a Discord channel.
func (p *Provider) Send(ctx context.Context, channelID string, msg provider.OutgoingMessage) error {
	if p.session == nil {
		return fmt.Errorf("discord session not connected")
	}

	files, embeds, extraContent := buildMediaAttachments(msg.Media)

	// Content over the limit must be sent as multiple messages; agent replies
	// routinely exceed it. Any content generated for remote (URL-only)
	// non-image media that Discord can only render via client-side link
	// unfurling is appended before chunking so it isn't dropped or, if
	// long, doesn't silently exceed the per-message limit on its own.
	content := msg.Content
	if extraContent != "" {
		if content != "" {
			content += "\n" + extraContent
		} else {
			content = extraContent
		}
	}
	chunks := splitMessage(content, maxMessageLength)

	for i, chunk := range chunks {
		data := &discordgo.MessageSend{
			Content: chunk,
		}

		// Files and embeds are attachments on the message itself, not the
		// text — they only belong on one of the (possibly several) chunked
		// messages. The first chunk carries them since it's the one most
		// likely to exist (a media-only send may have empty Content and
		// therefore just the one chunk).
		if i == 0 {
			data.Files = files
			data.Embeds = embeds
		}

		// Only the first message carries the reference; repeating it would
		// render as several separate replies to the same message.
		if i == 0 && msg.ReplyTo != "" {
			data.Reference = &discordgo.MessageReference{
				MessageID: msg.ReplyTo,
			}
		}

		if _, err := p.session.ChannelMessageSendComplex(channelID, data); err != nil {
			return fmt.Errorf("send message: %w", err)
		}
	}

	// Media-only sends (no Content, no extraContent) with no files/embeds
	// either would otherwise never call ChannelMessageSendComplex at all,
	// since splitMessage("", ...) returns a single empty chunk which the
	// loop above still sends — this is intentional: an OutgoingMessage
	// with only Files/Embeds set is a valid, common case (e.g. an
	// agent-generated image with no caption).

	return nil
}

// buildMediaAttachments maps OutgoingMessage.Media into the pieces
// discordgo's MessageSend accepts:
//
//   - Media with raw Data becomes a discordgo.File attachment, regardless
//     of type — Discord automatically renders image/video/audio previews
//     for message attachments, so no per-type special-casing is needed.
//   - Media with only a URL and MediaTypeImage becomes a MessageEmbed
//     (Image field, Caption as Description) — bot-sent image embeds are
//     well-supported and let a caption travel with the image.
//   - Media with only a URL and any other type has no reliable
//     manually-constructed embed equivalent (Discord's embed "video"
//     field is populated by Discord's own link-unfurling and is not
//     reliably renderable from a bot-set value) — the URL is returned as
//     extraContent instead, to be appended to the message text, where
//     Discord's client-side unfurl handles the preview.
func buildMediaAttachments(media []provider.Media) (files []*discordgo.File, embeds []*discordgo.MessageEmbed, extraContent string) {
	var urlLines []string
	for i, m := range media {
		switch {
		case len(m.Data) > 0:
			files = append(files, &discordgo.File{
				Name:        attachmentFilename(m, i),
				ContentType: m.MimeType,
				Reader:      bytes.NewReader(m.Data),
			})
		case m.URL != "" && m.Type == provider.MediaTypeImage:
			embeds = append(embeds, &discordgo.MessageEmbed{
				Image:       &discordgo.MessageEmbedImage{URL: m.URL},
				Description: m.Caption,
			})
		case m.URL != "":
			urlLines = append(urlLines, m.URL)
		}
	}
	return files, embeds, strings.Join(urlLines, "\n")
}

// attachmentFilename returns media.Filename if set, otherwise a
// deterministic fallback ("attachment-N.ext") derived from its position
// and, where recognizable, its MIME type — discordgo.File.Name must be
// non-empty.
func attachmentFilename(m provider.Media, index int) string {
	if m.Filename != "" {
		return m.Filename
	}
	name := "attachment-" + strconv.Itoa(index)
	if ext := extensionForMimeType(m.MimeType); ext != "" {
		name += ext
	}
	return name
}

// extensionForMimeType returns a plausible file extension for common MIME
// types, or "" if unrecognized. This is a display-name convenience only —
// discordgo.File.ContentType (set separately) is what actually governs
// how Discord treats the upload, not the filename extension.
func extensionForMimeType(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "image/png"):
		return ".png"
	case strings.HasPrefix(mimeType, "image/jpeg"), strings.HasPrefix(mimeType, "image/jpg"):
		return ".jpg"
	case strings.HasPrefix(mimeType, "image/gif"):
		return ".gif"
	case strings.HasPrefix(mimeType, "image/webp"):
		return ".webp"
	case strings.HasPrefix(mimeType, "video/mp4"):
		return ".mp4"
	case strings.HasPrefix(mimeType, "audio/mpeg"), strings.HasPrefix(mimeType, "audio/mp3"):
		return ".mp3"
	case strings.HasPrefix(mimeType, "audio/ogg"):
		return ".ogg"
	case strings.HasPrefix(mimeType, "application/pdf"):
		return ".pdf"
	default:
		return ""
	}
}

// splitMessage splits content into chunks of at most maxLen characters,
// breaking on newlines or spaces where possible so words stay intact.
// Content within the limit is returned unchanged as a single chunk.
func splitMessage(content string, maxLen int) []string {
	runes := []rune(content)
	if maxLen <= 0 || len(runes) <= maxLen {
		return []string{content}
	}

	var chunks []string
	for len(runes) > maxLen {
		// Prefer a natural break point, but only accept one in the latter half
		// of the window so a single long unbroken run still makes progress.
		// Paragraph breaks come first: splitting on any newline tends to strand
		// a heading at the end of a chunk, away from the text it introduces.
		breakPoint := maxLen
		if idx := lastIndexParagraphBreak(runes[:maxLen]); idx > maxLen/2 {
			breakPoint = idx
		} else if idx := lastIndexRune(runes[:maxLen], '\n'); idx > maxLen/2 {
			breakPoint = idx
		} else if idx := lastIndexRune(runes[:maxLen], ' '); idx > maxLen/2 {
			breakPoint = idx
		}

		if chunk := strings.TrimRight(string(runes[:breakPoint]), " \n"); chunk != "" {
			chunks = append(chunks, chunk)
		}

		// Drop the whitespace we broke on so it doesn't lead the next chunk.
		runes = runes[breakPoint:]
		for len(runes) > 0 && (runes[0] == '\n' || runes[0] == ' ') {
			runes = runes[1:]
		}
	}

	if rest := strings.TrimRight(string(runes), " \n"); rest != "" {
		chunks = append(chunks, rest)
	}

	// Only reachable for content that is entirely whitespace; return it as-is
	// rather than silently dropping the send.
	if len(chunks) == 0 {
		return []string{content}
	}

	return chunks
}

// lastIndexParagraphBreak returns the index of the first newline of the last
// blank-line separator, or -1 if there is none.
func lastIndexParagraphBreak(runes []rune) int {
	for i := len(runes) - 2; i >= 0; i-- {
		if runes[i] == '\n' && runes[i+1] == '\n' {
			return i
		}
	}
	return -1
}

// lastIndexRune returns the index of the last occurrence of r, or -1.
func lastIndexRune(runes []rune, r rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if runes[i] == r {
			return i
		}
	}
	return -1
}

// OnMessage registers a message handler.
func (p *Provider) OnMessage(handler provider.MessageHandler) {
	p.messageHandler = handler
}

// OnEvent registers an event handler.
func (p *Provider) OnEvent(handler provider.EventHandler) {
	p.eventHandler = handler
}

// convertIncoming converts a Discord message to an IncomingMessage.
func (p *Provider) convertIncoming(m *discordgo.MessageCreate) provider.IncomingMessage {
	chatType := provider.ChatTypeGroup
	// Check if it's a DM
	if m.GuildID == "" {
		chatType = provider.ChatTypeDM
	}

	// Check for thread
	if m.Thread != nil {
		chatType = provider.ChatTypeThread
	}

	return provider.IncomingMessage{
		ID:           m.ID,
		ProviderName: "discord",
		ChatID:       m.ChannelID,
		ChatType:     chatType,
		SenderID:     m.Author.ID,
		SenderName:   m.Author.Username,
		Content:      m.Content,
		Media:        convertAttachments(m.Attachments, m.Flags&discordgo.MessageFlagsIsVoiceMessage != 0),
		ReplyTo:      getReplyTo(m),
		Timestamp:    m.Timestamp,
		Metadata: map[string]any{
			"guild_id":      m.GuildID,
			"discriminator": m.Author.Discriminator,
		},
	}
}

// convertAttachments maps Discord message attachments to provider.Media,
// with their Discord-hosted URLs; downloadMedia fills in the bytes of the
// kinds handlers read. The audio of a voice message (voice true) is
// MediaTypeVoice.
func convertAttachments(attachments []*discordgo.MessageAttachment, voice bool) []provider.Media {
	if len(attachments) == 0 {
		return nil
	}
	media := make([]provider.Media, 0, len(attachments))
	for _, a := range attachments {
		t := mediaTypeForContentType(a.ContentType)
		if voice && t == provider.MediaTypeAudio {
			t = provider.MediaTypeVoice
		}
		media = append(media, provider.Media{
			Type:     t,
			URL:      a.URL,
			MimeType: a.ContentType,
			Filename: a.Filename,
		})
	}
	return media
}

// mediaTypeForContentType maps a MIME type's top-level type to a
// provider.MediaType, defaulting to MediaTypeDocument for anything that
// isn't recognizably image/video/audio (e.g. application/pdf, text/plain,
// or an attachment with no reported content type at all).
func mediaTypeForContentType(contentType string) provider.MediaType {
	switch {
	case strings.HasPrefix(contentType, "image/"):
		return provider.MediaTypeImage
	case strings.HasPrefix(contentType, "video/"):
		return provider.MediaTypeVideo
	case strings.HasPrefix(contentType, "audio/"):
		return provider.MediaTypeAudio
	default:
		return provider.MediaTypeDocument
	}
}

// getReplyTo extracts the reply-to message ID if present.
func getReplyTo(m *discordgo.MessageCreate) string {
	if m.MessageReference != nil {
		return m.MessageReference.MessageID
	}
	return ""
}

// Voice returns the voice manager. Returns nil if voice is not configured.
func (p *Provider) Voice() *VoiceManager {
	return p.voiceManager
}

// JoinVoice joins a voice channel. Shorthand for Voice().JoinChannel().
func (p *Provider) JoinVoice(ctx context.Context, guildID, channelID string) error {
	if p.voiceManager == nil {
		return fmt.Errorf("voice not configured")
	}
	return p.voiceManager.JoinChannel(ctx, guildID, channelID)
}

// LeaveVoice leaves a voice channel. Shorthand for Voice().LeaveChannel().
func (p *Provider) LeaveVoice(guildID string) error {
	if p.voiceManager == nil {
		return fmt.Errorf("voice not configured")
	}
	return p.voiceManager.LeaveChannel(guildID)
}

// Ensure Provider implements provider.Provider interface.
var _ provider.Provider = (*Provider)(nil)
