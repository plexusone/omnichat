package telegram

import (
	"context"
	"fmt"
	"io"

	"gopkg.in/telebot.v3"

	"github.com/plexusone/omnichat/provider"
)

// DefaultMaxMediaBytes is the largest attachment the provider downloads by
// default: 20 MB, the most the Bot API serves through getFile.
const DefaultMaxMediaBytes int64 = 20 << 20

// messageText is a message's text, or the caption of its media.
func messageText(m *telebot.Message) string {
	if m.Text != "" {
		return m.Text
	}
	return m.Caption
}

// describeMedia maps a message's attachment to provider.Media, without its
// contents, and returns the file to download. It returns nil for a message
// without media.
func describeMedia(m *telebot.Message) (*provider.Media, *telebot.File) {
	switch {
	case m.Photo != nil:
		return &provider.Media{Type: provider.MediaTypeImage, MimeType: "image/jpeg"}, &m.Photo.File
	case m.Voice != nil:
		mime := m.Voice.MIME
		if mime == "" {
			mime = "audio/ogg"
		}
		return &provider.Media{Type: provider.MediaTypeVoice, MimeType: mime}, &m.Voice.File
	case m.Audio != nil:
		return &provider.Media{Type: provider.MediaTypeAudio, MimeType: m.Audio.MIME, Filename: m.Audio.FileName}, &m.Audio.File
	case m.Video != nil:
		return &provider.Media{Type: provider.MediaTypeVideo, MimeType: m.Video.MIME, Filename: m.Video.FileName}, &m.Video.File
	case m.VideoNote != nil:
		return &provider.Media{Type: provider.MediaTypeVideo, MimeType: "video/mp4"}, &m.VideoNote.File
	case m.Animation != nil:
		return &provider.Media{Type: provider.MediaTypeVideo, MimeType: m.Animation.MIME, Filename: m.Animation.FileName}, &m.Animation.File
	case m.Sticker != nil:
		return &provider.Media{Type: provider.MediaTypeImage, MimeType: "image/webp"}, &m.Sticker.File
	case m.Document != nil:
		return &provider.Media{Type: provider.MediaTypeDocument, MimeType: m.Document.MIME, Filename: m.Document.FileName}, &m.Document.File
	default:
		return nil, nil
	}
}

// incomingMedia is the message's attachment with its contents. An
// attachment that is too large or fails to download still arrives,
// without Data, so the message is not lost.
func (p *Provider) incomingMedia(ctx context.Context, m *telebot.Message) []provider.Media {
	media, file := describeMedia(m)
	if media == nil {
		return nil
	}
	if p.maxMediaBytes < 0 {
		return []provider.Media{*media}
	}
	if file.FileSize > p.maxMediaBytes {
		p.logger.Warn("telegram attachment too large to download",
			"chat", m.Chat.ID, "size", file.FileSize, "limit", p.maxMediaBytes)
		return []provider.Media{*media}
	}
	data, err := p.download(ctx, file)
	if err != nil {
		p.logger.Warn("telegram attachment download failed",
			"chat", m.Chat.ID, "type", string(media.Type), "error", err)
		return []provider.Media{*media}
	}
	media.Data = data
	return []provider.Media{*media}
}

// download reads file's contents, up to the size limit.
func (p *Provider) download(ctx context.Context, file *telebot.File) ([]byte, error) {
	fetch := p.fetchFile
	if fetch == nil {
		if p.bot == nil {
			return nil, fmt.Errorf("telegram bot not connected")
		}
		fetch = p.bot.File
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rc, err := fetch(file)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(rc, p.maxMediaBytes+1))
	closeErr := rc.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > p.maxMediaBytes {
		return nil, fmt.Errorf("attachment exceeds %d bytes", p.maxMediaBytes)
	}
	return data, nil
}
