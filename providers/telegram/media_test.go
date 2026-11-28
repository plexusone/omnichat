package telegram

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"gopkg.in/telebot.v3"

	"github.com/plexusone/omnichat/provider"
)

func newTestProvider(t *testing.T, max int64, files map[string]string) *Provider {
	t.Helper()
	p, err := New(Config{Token: "t", MaxMediaBytes: max})
	if err != nil {
		t.Fatal(err)
	}
	p.fetchFile = func(f *telebot.File) (io.ReadCloser, error) {
		body, ok := files[f.FileID]
		if !ok {
			return nil, errors.New("not found")
		}
		return io.NopCloser(strings.NewReader(body)), nil
	}
	return p
}

func message() *telebot.Message {
	return &telebot.Message{ID: 7, Chat: &telebot.Chat{ID: 42, Type: telebot.ChatPrivate}, Sender: &telebot.User{ID: 1, FirstName: "Ada"}}
}

func TestIncomingVoice(t *testing.T) {
	p := newTestProvider(t, 0, map[string]string{"v1": "ogg-bytes"})
	m := message()
	m.Voice = &telebot.Voice{File: telebot.File{FileID: "v1", FileSize: 9}}

	media := p.incomingMedia(context.Background(), m)
	if len(media) != 1 {
		t.Fatalf("len(media) = %d, want 1", len(media))
	}
	if media[0].Type != provider.MediaTypeVoice || media[0].MimeType != "audio/ogg" || string(media[0].Data) != "ogg-bytes" {
		t.Errorf("media = %+v, want voice audio/ogg with data", media[0])
	}
}

func TestIncomingPhotoWithCaption(t *testing.T) {
	p := newTestProvider(t, 0, map[string]string{"p1": "jpeg"})
	m := message()
	m.Photo = &telebot.Photo{File: telebot.File{FileID: "p1"}}
	m.Caption = "what is this?"

	msg := p.convertIncoming(m)
	if msg.Content != "what is this?" {
		t.Errorf("Content = %q, want the caption", msg.Content)
	}
	media := p.incomingMedia(context.Background(), m)
	if media[0].Type != provider.MediaTypeImage || string(media[0].Data) != "jpeg" {
		t.Errorf("media = %+v, want image with data", media[0])
	}
}

func TestIncomingMediaKinds(t *testing.T) {
	cases := []struct {
		name string
		set  func(*telebot.Message)
		want provider.MediaType
	}{
		{"audio", func(m *telebot.Message) { m.Audio = &telebot.Audio{MIME: "audio/mpeg"} }, provider.MediaTypeAudio},
		{"video", func(m *telebot.Message) { m.Video = &telebot.Video{} }, provider.MediaTypeVideo},
		{"video note", func(m *telebot.Message) { m.VideoNote = &telebot.VideoNote{} }, provider.MediaTypeVideo},
		{"animation", func(m *telebot.Message) { m.Animation = &telebot.Animation{} }, provider.MediaTypeVideo},
		{"sticker", func(m *telebot.Message) { m.Sticker = &telebot.Sticker{} }, provider.MediaTypeImage},
		{"document", func(m *telebot.Message) { m.Document = &telebot.Document{FileName: "a.pdf"} }, provider.MediaTypeDocument},
	}
	for _, c := range cases {
		m := message()
		c.set(m)
		media, _ := describeMedia(m)
		if media == nil || media.Type != c.want {
			t.Errorf("%s: media = %+v, want type %s", c.name, media, c.want)
		}
	}
	if media, _ := describeMedia(message()); media != nil {
		t.Errorf("text message has media %+v", media)
	}
}

func TestIncomingMediaKeptWithoutData(t *testing.T) {
	p := newTestProvider(t, 4, map[string]string{"big": "too large", "ok": "abcd"})

	m := message()
	m.Voice = &telebot.Voice{File: telebot.File{FileID: "big", FileSize: 100}}
	if media := p.incomingMedia(context.Background(), m); len(media) != 1 || media[0].Data != nil {
		t.Errorf("oversized by FileSize: %+v", media)
	}

	m.Voice = &telebot.Voice{File: telebot.File{FileID: "big"}}
	if media := p.incomingMedia(context.Background(), m); len(media) != 1 || media[0].Data != nil {
		t.Errorf("oversized when read: %+v", media)
	}

	m.Voice = &telebot.Voice{File: telebot.File{FileID: "missing"}}
	if media := p.incomingMedia(context.Background(), m); len(media) != 1 || media[0].Data != nil {
		t.Errorf("failed download: %+v", media)
	}

	m.Voice = &telebot.Voice{File: telebot.File{FileID: "ok"}}
	if media := p.incomingMedia(context.Background(), m); string(media[0].Data) != "abcd" {
		t.Errorf("at the limit: %+v", media)
	}

	off := newTestProvider(t, -1, map[string]string{"ok": "abcd"})
	if media := off.incomingMedia(context.Background(), m); len(media) != 1 || media[0].Data != nil {
		t.Errorf("downloads disabled: %+v", media)
	}
}
