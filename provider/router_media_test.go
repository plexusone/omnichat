package provider

import (
	"context"
	"testing"
)

// mockMediaAgent implements MediaAgentProcessor.
type mockMediaAgent struct {
	mockAgent
	lastMessage IncomingMessage
	mediaCalls  int
}

func (m *mockMediaAgent) ProcessMessage(_ context.Context, _ string, msg IncomingMessage) (string, error) {
	m.mediaCalls++
	m.lastMessage = msg
	return "saw it", nil
}

func imageOnly() IncomingMessage {
	return IncomingMessage{ID: "1", ProviderName: "test", ChatID: "c",
		Media: []Media{{Type: MediaTypeImage, Data: []byte("png")}}}
}

func newMediaRouter(agent AgentProcessor) (*Router, *mockProvider) {
	r := NewRouter(nil)
	p := &mockProvider{name: "test"}
	r.Register(p)
	r.SetAgent(agent)
	return r, p
}

func TestProcessWithAgent_ImageOnlyTextAgentReplies(t *testing.T) {
	agent := &mockAgent{}
	r, p := newMediaRouter(agent)
	if err := r.ProcessWithAgent()(context.Background(), imageOnly()); err != nil {
		t.Fatal(err)
	}
	if agent.processCalls != 0 {
		t.Errorf("text agent called %d times for an image", agent.processCalls)
	}
	if len(p.sentMessages) != 1 || p.sentMessages[0].Content != DefaultUnsupportedMediaReply {
		t.Fatalf("sent = %+v, want the unsupported-media reply", p.sentMessages)
	}
	if p.sentMessages[0].ReplyTo != "1" {
		t.Errorf("ReplyTo = %q, want 1", p.sentMessages[0].ReplyTo)
	}
}

func TestProcessWithAgent_UnsupportedReplyOverride(t *testing.T) {
	r, p := newMediaRouter(&mockAgent{})
	r.SetUnsupportedMediaReply("")
	if err := r.ProcessWithAgent()(context.Background(), imageOnly()); err != nil {
		t.Fatal(err)
	}
	if len(p.sentMessages) != 0 {
		t.Errorf("sent %+v with the reply turned off", p.sentMessages)
	}

	r.SetUnsupportedMediaReply("text only, please")
	if err := r.ProcessWithAgent()(context.Background(), imageOnly()); err != nil {
		t.Fatal(err)
	}
	if len(p.sentMessages) != 1 || p.sentMessages[0].Content != "text only, please" {
		t.Errorf("sent = %+v, want the custom reply", p.sentMessages)
	}
}

func TestProcessWithAgent_MediaAgentGetsImage(t *testing.T) {
	agent := &mockMediaAgent{}
	r, p := newMediaRouter(agent)
	msg := imageOnly()
	msg.Content = "what is this?"
	if err := r.ProcessWithAgent()(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if agent.mediaCalls != 1 || agent.processCalls != 0 {
		t.Fatalf("media calls %d, text calls %d", agent.mediaCalls, agent.processCalls)
	}
	if agent.lastMessage.Content != "what is this?" || len(agent.lastMessage.Media) != 1 {
		t.Errorf("agent got %+v", agent.lastMessage)
	}
	if len(p.sentMessages) != 1 || p.sentMessages[0].Content != "saw it" {
		t.Errorf("sent = %+v", p.sentMessages)
	}
}

func TestProcessWithAgent_EmptyMessageSkipped(t *testing.T) {
	agent := &mockAgent{}
	r, p := newMediaRouter(agent)
	if err := r.ProcessWithAgent()(context.Background(), IncomingMessage{ProviderName: "test", ChatID: "c"}); err != nil {
		t.Fatal(err)
	}
	if agent.processCalls != 0 || len(p.sentMessages) != 0 {
		t.Errorf("empty message processed: calls %d, sent %d", agent.processCalls, len(p.sentMessages))
	}
}

func TestProcessWithVoice_VoiceWithoutDataReplies(t *testing.T) {
	agent := &mockAgent{}
	voice := &mockVoiceProcessor{responseMode: "never"}
	r, p := newMediaRouter(agent)
	msg := IncomingMessage{ID: "1", ProviderName: "test", ChatID: "c",
		Media: []Media{{Type: MediaTypeVoice, URL: "https://cdn.example.com/v.ogg"}}}
	if err := r.ProcessWithVoice(voice)(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if voice.transcribeCalls != 0 {
		t.Errorf("transcribed a voice message with no data")
	}
	if len(p.sentMessages) != 1 || p.sentMessages[0].Content != DefaultUnsupportedMediaReplyVoice {
		t.Errorf("sent = %+v, want the unsupported-media reply", p.sentMessages)
	}
}

func TestProcessWithVoice_ImageOnlyReplies(t *testing.T) {
	r, p := newMediaRouter(&mockAgent{})
	if err := r.ProcessWithVoice(&mockVoiceProcessor{responseMode: "never"})(context.Background(), imageOnly()); err != nil {
		t.Fatal(err)
	}
	if len(p.sentMessages) != 1 || p.sentMessages[0].Content != DefaultUnsupportedMediaReplyVoice {
		t.Errorf("sent = %+v, want the unsupported-media reply", p.sentMessages)
	}
}

func TestProcessWithVoice_CaptionAndTranscript(t *testing.T) {
	agent := &mockMediaAgent{}
	voice := &mockVoiceProcessor{responseMode: "never"}
	r, _ := newMediaRouter(agent)
	msg := IncomingMessage{ID: "1", ProviderName: "test", ChatID: "c", Content: "listen:",
		Media: []Media{{Type: MediaTypeVoice, Data: []byte("ogg")}, {Type: MediaTypeImage, Data: []byte("png")}}}
	if err := r.ProcessWithVoice(voice)(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	got := agent.lastMessage
	if len(got.Media) != 1 || got.Media[0].Type != MediaTypeImage {
		t.Errorf("media after transcription = %+v, want only the image", got.Media)
	}
	if got.Content == "listen:" || len(got.Content) <= len("listen:") {
		t.Errorf("content = %q, want the caption and the transcript", got.Content)
	}
	if len(msg.Media) != 2 {
		t.Errorf("the caller's message was changed: %+v", msg.Media)
	}
}
