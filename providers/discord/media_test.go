package discord

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"github.com/plexusone/omnichat/provider"
)

func TestBuildMediaAttachments_DataBecomesFile(t *testing.T) {
	media := []provider.Media{
		{Type: provider.MediaTypeImage, Data: []byte("fake-png-bytes"), MimeType: "image/png", Filename: "photo.png"},
	}
	files, embeds, extra := buildMediaAttachments(media)

	if len(files) != 1 {
		t.Fatalf("len(files) = %d, want 1", len(files))
	}
	if files[0].Name != "photo.png" || files[0].ContentType != "image/png" {
		t.Errorf("files[0] = %+v, want Name=photo.png ContentType=image/png", files[0])
	}
	got, err := io.ReadAll(files[0].Reader)
	if err != nil || string(got) != "fake-png-bytes" {
		t.Errorf("files[0].Reader content = %q, err=%v, want fake-png-bytes", got, err)
	}
	if len(embeds) != 0 || extra != "" {
		t.Errorf("embeds=%v extra=%q, want both empty when Data is present", embeds, extra)
	}
}

func TestBuildMediaAttachments_DataAnyTypeBecomesFile(t *testing.T) {
	// Discord auto-previews image/video/audio attachments regardless of
	// type, so every type with Data should produce a File, not just images.
	for _, mt := range []provider.MediaType{provider.MediaTypeVideo, provider.MediaTypeAudio, provider.MediaTypeDocument} {
		media := []provider.Media{{Type: mt, Data: []byte("x"), MimeType: "application/octet-stream"}}
		files, _, _ := buildMediaAttachments(media)
		if len(files) != 1 {
			t.Errorf("type %s: len(files) = %d, want 1", mt, len(files))
		}
	}
}

func TestBuildMediaAttachments_RemoteImageBecomesEmbed(t *testing.T) {
	media := []provider.Media{
		{Type: provider.MediaTypeImage, URL: "https://example.com/cat.png", Caption: "a cat"},
	}
	files, embeds, extra := buildMediaAttachments(media)

	if len(files) != 0 {
		t.Errorf("len(files) = %d, want 0", len(files))
	}
	if len(embeds) != 1 {
		t.Fatalf("len(embeds) = %d, want 1", len(embeds))
	}
	if embeds[0].Image == nil || embeds[0].Image.URL != "https://example.com/cat.png" {
		t.Errorf("embeds[0].Image = %+v, want URL https://example.com/cat.png", embeds[0].Image)
	}
	if embeds[0].Description != "a cat" {
		t.Errorf("embeds[0].Description = %q, want %q", embeds[0].Description, "a cat")
	}
	if extra != "" {
		t.Errorf("extra = %q, want empty", extra)
	}
}

func TestBuildMediaAttachments_RemoteNonImageBecomesContentLine(t *testing.T) {
	media := []provider.Media{
		{Type: provider.MediaTypeVideo, URL: "https://example.com/clip.mp4"},
		{Type: provider.MediaTypeAudio, URL: "https://example.com/song.mp3"},
	}
	files, embeds, extra := buildMediaAttachments(media)

	if len(files) != 0 || len(embeds) != 0 {
		t.Errorf("files=%v embeds=%v, want both empty for remote non-image media", files, embeds)
	}
	want := "https://example.com/clip.mp4\nhttps://example.com/song.mp3"
	if extra != want {
		t.Errorf("extra = %q, want %q", extra, want)
	}
}

func TestBuildMediaAttachments_Empty(t *testing.T) {
	files, embeds, extra := buildMediaAttachments(nil)
	if files != nil || embeds != nil || extra != "" {
		t.Errorf("buildMediaAttachments(nil) = (%v, %v, %q), want all zero", files, embeds, extra)
	}
}

func TestAttachmentFilename(t *testing.T) {
	tests := []struct {
		name string
		m    provider.Media
		idx  int
		want string
	}{
		{"explicit filename wins", provider.Media{Filename: "report.pdf", MimeType: "application/pdf"}, 0, "report.pdf"},
		{"recognized mime type", provider.Media{MimeType: "image/png"}, 2, "attachment-2.png"},
		{"unrecognized mime type", provider.Media{MimeType: "application/x-custom"}, 0, "attachment-0"},
		{"no mime type", provider.Media{}, 5, "attachment-5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := attachmentFilename(tt.m, tt.idx); got != tt.want {
				t.Errorf("attachmentFilename() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMediaTypeForContentType(t *testing.T) {
	tests := []struct {
		contentType string
		want        provider.MediaType
	}{
		{"image/png", provider.MediaTypeImage},
		{"image/jpeg", provider.MediaTypeImage},
		{"video/mp4", provider.MediaTypeVideo},
		{"audio/mpeg", provider.MediaTypeAudio},
		{"application/pdf", provider.MediaTypeDocument},
		{"text/plain", provider.MediaTypeDocument},
		{"", provider.MediaTypeDocument},
	}
	for _, tt := range tests {
		if got := mediaTypeForContentType(tt.contentType); got != tt.want {
			t.Errorf("mediaTypeForContentType(%q) = %q, want %q", tt.contentType, got, tt.want)
		}
	}
}

func TestConvertAttachments(t *testing.T) {
	attachments := []*discordgo.MessageAttachment{
		{URL: "https://cdn.discordapp.com/a.png", Filename: "a.png", ContentType: "image/png"},
		{URL: "https://cdn.discordapp.com/b.pdf", Filename: "b.pdf", ContentType: "application/pdf"},
	}
	media := convertAttachments(attachments, false)

	if len(media) != 2 {
		t.Fatalf("len(media) = %d, want 2", len(media))
	}
	if media[0].Type != provider.MediaTypeImage || media[0].URL != "https://cdn.discordapp.com/a.png" || media[0].Filename != "a.png" {
		t.Errorf("media[0] = %+v, want image a.png", media[0])
	}
	if media[1].Type != provider.MediaTypeDocument || media[1].Filename != "b.pdf" {
		t.Errorf("media[1] = %+v, want document b.pdf", media[1])
	}
}

func TestConvertAttachments_Empty(t *testing.T) {
	if got := convertAttachments(nil, false); got != nil {
		t.Errorf("convertAttachments(nil) = %v, want nil", got)
	}
}

func TestConvertAttachments_VoiceMessage(t *testing.T) {
	attachments := []*discordgo.MessageAttachment{
		{URL: "https://cdn.discordapp.com/voice-message.ogg", Filename: "voice-message.ogg", ContentType: "audio/ogg"},
	}
	if got := convertAttachments(attachments, true)[0].Type; got != provider.MediaTypeVoice {
		t.Errorf("voice message type = %q, want voice", got)
	}
	if got := convertAttachments(attachments, false)[0].Type; got != provider.MediaTypeAudio {
		t.Errorf("audio file type = %q, want audio", got)
	}
}

// attachmentServer is an http.RoundTripper serving attachment bodies by
// URL, so download tests need no listening socket.
type attachmentServer map[string]string

func (s attachmentServer) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := s[req.URL.String()]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)), Header: http.Header{}}, nil
}

func TestDownloadMedia(t *testing.T) {
	p, err := New(Config{Token: "t", MaxMediaBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	p.httpClient = &http.Client{Transport: attachmentServer{
		"https://cdn.discordapp.com/v.ogg":   "voice",
		"https://cdn.discordapp.com/a.png":   "png",
		"https://cdn.discordapp.com/big.png": "0123456789abc",
		"https://cdn.discordapp.com/d.pdf":   "pdf",
	}}
	media := []provider.Media{
		{Type: provider.MediaTypeVoice, URL: "https://cdn.discordapp.com/v.ogg"},
		{Type: provider.MediaTypeImage, URL: "https://cdn.discordapp.com/a.png"},
		{Type: provider.MediaTypeImage, URL: "https://cdn.discordapp.com/big.png"},
		{Type: provider.MediaTypeDocument, URL: "https://cdn.discordapp.com/d.pdf"},
		{Type: provider.MediaTypeImage, URL: "https://cdn.discordapp.com/missing.png"},
		{Type: provider.MediaTypeImage, URL: "http://cdn.discordapp.com/a.png"},
	}
	p.downloadMedia(context.Background(), media)

	want := []string{"voice", "png", "", "", "", ""}
	for i, w := range want {
		if string(media[i].Data) != w {
			t.Errorf("media[%d].Data = %q, want %q", i, media[i].Data, w)
		}
		if media[i].URL == "" {
			t.Errorf("media[%d] lost its URL", i)
		}
	}
}

func TestDownloadMedia_Disabled(t *testing.T) {
	p, err := New(Config{Token: "t", MaxMediaBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	p.httpClient = &http.Client{Transport: attachmentServer{"https://cdn.discordapp.com/v.ogg": "voice"}}
	media := []provider.Media{{Type: provider.MediaTypeVoice, URL: "https://cdn.discordapp.com/v.ogg"}}
	p.downloadMedia(context.Background(), media)
	if media[0].Data != nil {
		t.Errorf("downloaded with MaxMediaBytes -1: %q", media[0].Data)
	}
}
