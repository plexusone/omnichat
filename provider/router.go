package provider

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

// AgentProcessor processes messages through an AI agent.
type AgentProcessor interface {
	Process(ctx context.Context, sessionID, content string) (string, error)
}

// MediaAgentProcessor is an AgentProcessor that also reads a message's
// media, such as images. The router hands it the whole message, with its
// Media, whenever the message has text or media. An agent that implements
// only AgentProcessor receives text alone.
type MediaAgentProcessor interface {
	AgentProcessor
	ProcessMessage(ctx context.Context, sessionID string, msg IncomingMessage) (string, error)
}

// Replies the router sends when a message holds only media that a
// text-only agent cannot read. SetUnsupportedMediaReply replaces both.
const (
	DefaultUnsupportedMediaReply      = "Sorry, I can only read text messages."
	DefaultUnsupportedMediaReplyVoice = "Sorry, I can only read text and voice messages."
)

// VoiceProcessor handles voice transcription and synthesis.
type VoiceProcessor interface {
	// TranscribeAudio converts audio to text.
	TranscribeAudio(ctx context.Context, audio []byte, mimeType string) (string, error)
	// SynthesizeSpeech converts text to audio. Returns audio bytes and MIME type.
	SynthesizeSpeech(ctx context.Context, text string) ([]byte, string, error)
	// ResponseMode returns the voice response mode ("auto", "always", "never").
	ResponseMode() string
}

// Router routes messages between providers and handlers.
type Router struct {
	providers map[string]Provider
	handlers  []RouteHandler
	agent     AgentProcessor
	logger    *slog.Logger
	mu        sync.RWMutex

	// unsupportedReply replaces the default unsupported-media replies
	// when set; an empty string sends none.
	unsupportedReply *string
}

// RouteHandler processes routed messages.
type RouteHandler struct {
	Pattern RoutePattern
	Handler MessageHandler
}

// RoutePattern defines which messages to match.
type RoutePattern struct {
	// Providers limits to specific providers (empty = all).
	Providers []string

	// ChatTypes limits to specific chat types (empty = all).
	ChatTypes []ChatType

	// Prefix matches messages starting with a prefix.
	Prefix string
}

// NewRouter creates a new message router.
func NewRouter(logger *slog.Logger) *Router {
	if logger == nil {
		logger = slog.Default()
	}
	return &Router{
		providers: make(map[string]Provider),
		handlers:  []RouteHandler{},
		logger:    logger,
	}
}

// SetAgent sets the agent processor for the router.
func (r *Router) SetAgent(agent AgentProcessor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agent = agent
}

// SetUnsupportedMediaReply sets the reply sent when a message holds only
// media the agent cannot read, such as an image for a text-only agent.
// An empty string sends no reply.
func (r *Router) SetUnsupportedMediaReply(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.unsupportedReply = &text
}

// unsupportedMediaReply is the reply for a message the agent cannot read,
// def unless SetUnsupportedMediaReply replaced it.
func (r *Router) unsupportedMediaReply(def string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.unsupportedReply != nil {
		return *r.unsupportedReply
	}
	return def
}

// runAgent processes msg, whose readable text is content, through agent.
// handled is false when there was nothing to process: no text and no media.
// A message with only media goes to a MediaAgentProcessor; for a text-only
// agent the reply is the unsupported-media reply, which may be empty.
func (r *Router) runAgent(ctx context.Context, agent AgentProcessor, sessionID string, msg IncomingMessage, content, unsupported string) (response string, handled bool, err error) {
	if ma, ok := agent.(MediaAgentProcessor); ok && (content != "" || len(msg.Media) > 0) {
		msg.Content = content
		response, err = ma.ProcessMessage(ctx, sessionID, msg)
		return response, true, err
	}
	if content == "" {
		if len(msg.Media) == 0 {
			r.logger.Info("message has no text or media, not processed",
				"provider", msg.ProviderName,
				"chat", msg.ChatID)
			return "", false, nil
		}
		r.logger.Info("message has only media the agent cannot read",
			"provider", msg.ProviderName,
			"chat", msg.ChatID,
			"media", len(msg.Media),
			"media_type", string(msg.Media[0].Type))
		return r.unsupportedMediaReply(unsupported), true, nil
	}
	response, err = agent.Process(ctx, sessionID, content)
	return response, true, err
}

// ProcessWithAgent creates a message handler that processes through the agent and sends responses.
// A message with only media goes to a MediaAgentProcessor; a text-only
// agent's sender gets DefaultUnsupportedMediaReply instead of silence.
func (r *Router) ProcessWithAgent() MessageHandler {
	return func(ctx context.Context, msg IncomingMessage) error {
		r.mu.RLock()
		agent := r.agent
		r.mu.RUnlock()

		if agent == nil {
			r.logger.Warn("no agent configured, message not processed",
				"provider", msg.ProviderName,
				"chat", msg.ChatID)
			return nil
		}

		// Use chatID as session ID for conversation continuity
		sessionID := fmt.Sprintf("%s:%s", msg.ProviderName, msg.ChatID)

		r.logger.Info("processing message",
			"provider", msg.ProviderName,
			"chat", msg.ChatID,
			"from", msg.SenderName)

		response, handled, err := r.runAgent(ctx, agent, sessionID, msg, msg.Content, DefaultUnsupportedMediaReply)
		if !handled {
			return nil
		}
		if err == nil && response == "" {
			return nil
		}
		if err != nil {
			r.logger.Error("agent processing error",
				"provider", msg.ProviderName,
				"chat", msg.ChatID,
				"error", err)
			return err
		}

		r.logger.Info("agent response received",
			"provider", msg.ProviderName,
			"chat", msg.ChatID,
			"response_length", len(response))

		// Send response back to the same provider/chat
		if err := r.Send(ctx, msg.ProviderName, msg.ChatID, OutgoingMessage{
			Content: response,
			ReplyTo: msg.ID,
		}); err != nil {
			r.logger.Error("failed to send response",
				"provider", msg.ProviderName,
				"chat", msg.ChatID,
				"error", err)
			return err
		}

		r.logger.Info("response sent",
			"provider", msg.ProviderName,
			"chat", msg.ChatID)
		return nil
	}
}

// ProcessWithVoice creates a message handler with voice transcription and synthesis.
// It transcribes incoming voice notes, processes through the agent, and optionally
// responds with synthesized voice based on the voice processor's response mode.
func (r *Router) ProcessWithVoice(voice VoiceProcessor) MessageHandler {
	return func(ctx context.Context, msg IncomingMessage) error {
		r.mu.RLock()
		agent := r.agent
		r.mu.RUnlock()

		if agent == nil {
			r.logger.Warn("no agent configured, message not processed",
				"provider", msg.ProviderName,
				"chat", msg.ChatID)
			return nil
		}

		// Use chatID as session ID for conversation continuity
		sessionID := fmt.Sprintf("%s:%s", msg.ProviderName, msg.ChatID)

		// Check if incoming message has voice/audio media
		var incomingVoice bool
		content := msg.Content

		for i, media := range msg.Media {
			if media.Type != MediaTypeVoice && media.Type != MediaTypeAudio {
				continue
			}
			if len(media.Data) == 0 {
				// The provider passed only a link; there is nothing to
				// transcribe, so the message is treated as other media.
				r.logger.Warn("voice message has no audio data to transcribe",
					"provider", msg.ProviderName,
					"chat", msg.ChatID)
				continue
			}
			incomingVoice = true
			// Transcribe the audio
			transcribed, err := voice.TranscribeAudio(ctx, media.Data, media.MimeType)
			if err != nil {
				r.logger.Error("transcription failed",
					"provider", msg.ProviderName,
					"chat", msg.ChatID,
					"error", err)
				return err
			}
			if content != "" && transcribed != "" {
				content += "\n\n" + transcribed
			} else if transcribed != "" {
				content = transcribed
			}
			// The transcript stands for the audio from here on.
			rest := make([]Media, 0, len(msg.Media)-1)
			rest = append(rest, msg.Media[:i]...)
			msg.Media = append(rest, msg.Media[i+1:]...)
			r.logger.Info("voice message transcribed",
				"provider", msg.ProviderName,
				"chat", msg.ChatID,
				"text_length", len(transcribed))
			break
		}

		r.logger.Info("processing message",
			"provider", msg.ProviderName,
			"chat", msg.ChatID,
			"from", msg.SenderName,
			"voice_input", incomingVoice)

		// Process through agent
		response, handled, err := r.runAgent(ctx, agent, sessionID, msg, content, DefaultUnsupportedMediaReplyVoice)
		if !handled {
			return nil
		}
		if err == nil && response == "" {
			return nil
		}
		if err != nil {
			r.logger.Error("agent processing error",
				"provider", msg.ProviderName,
				"chat", msg.ChatID,
				"error", err)
			return err
		}

		// Determine if we should respond with voice
		respondWithVoice := false
		switch voice.ResponseMode() {
		case "always":
			respondWithVoice = true
		case "auto":
			respondWithVoice = incomingVoice
		case "never":
			respondWithVoice = false
		}

		// Check if response contains URLs (need text for clickable links)
		hasURLs := containsURL(response)

		// Build response
		outMsg := OutgoingMessage{
			ReplyTo: msg.ID,
		}

		if respondWithVoice {
			// Synthesize speech
			audioData, mimeType, err := voice.SynthesizeSpeech(ctx, response)
			if err != nil {
				r.logger.Error("speech synthesis failed",
					"provider", msg.ProviderName,
					"chat", msg.ChatID,
					"error", err)
				// Fall back to text response
				outMsg.Content = response
			} else {
				outMsg.Media = append(outMsg.Media, Media{
					Type:     MediaTypeVoice,
					Data:     audioData,
					MimeType: mimeType,
				})
				// Also include text if response has URLs so user can click them
				if hasURLs {
					outMsg.Content = response
					r.logger.Info("voice response with text (URLs detected)",
						"provider", msg.ProviderName,
						"chat", msg.ChatID,
						"audio_size", len(audioData))
				} else {
					r.logger.Info("voice response synthesized",
						"provider", msg.ProviderName,
						"chat", msg.ChatID,
						"audio_size", len(audioData))
				}
			}
		} else {
			outMsg.Content = response
		}

		// Send response back to the same provider/chat
		return r.Send(ctx, msg.ProviderName, msg.ChatID, outMsg)
	}
}

// Register adds a provider to the router.
func (r *Router) Register(provider Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()

	name := provider.Name()
	r.providers[name] = provider

	// Set up message handler
	provider.OnMessage(func(ctx context.Context, msg IncomingMessage) error {
		return r.route(ctx, msg)
	})

	r.logger.Info("provider registered", "name", name)
}

// Unregister removes a provider from the router.
func (r *Router) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.providers, name)
	r.logger.Info("provider unregistered", "name", name)
}

// OnMessage adds a message handler with a pattern.
func (r *Router) OnMessage(pattern RoutePattern, handler MessageHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers = append(r.handlers, RouteHandler{
		Pattern: pattern,
		Handler: handler,
	})
}

// Send sends a message to a specific provider and chat.
func (r *Router) Send(ctx context.Context, providerName, chatID string, msg OutgoingMessage) error {
	r.mu.RLock()
	provider, ok := r.providers[providerName]
	r.mu.RUnlock()

	if !ok {
		return fmt.Errorf("provider not found: %s", providerName)
	}

	return provider.Send(ctx, chatID, msg)
}

// Broadcast sends a message to all registered providers.
func (r *Router) Broadcast(ctx context.Context, chatIDs map[string]string, msg OutgoingMessage) error {
	r.mu.RLock()
	providers := make(map[string]Provider, len(r.providers))
	for k, v := range r.providers {
		providers[k] = v
	}
	r.mu.RUnlock()

	var errs []error
	for name, chatID := range chatIDs {
		if provider, ok := providers[name]; ok {
			if err := provider.Send(ctx, chatID, msg); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("broadcast errors: %v", errs)
	}
	return nil
}

// ConnectAll connects all registered providers.
func (r *Router) ConnectAll(ctx context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for name, provider := range r.providers {
		if err := provider.Connect(ctx); err != nil {
			return fmt.Errorf("connect %s: %w", name, err)
		}
		r.logger.Info("provider connected", "name", name)
	}
	return nil
}

// DisconnectAll disconnects all registered providers.
func (r *Router) DisconnectAll(ctx context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var errs []error
	for name, provider := range r.providers {
		if err := provider.Disconnect(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		} else {
			r.logger.Info("provider disconnected", "name", name)
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("disconnect errors: %v", errs)
	}
	return nil
}

// GetProvider returns a provider by name.
func (r *Router) GetProvider(name string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[name]
	return p, ok
}

// ListProviders returns all registered provider names.
func (r *Router) ListProviders() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	return names
}

// route dispatches a message to matching handlers.
func (r *Router) route(ctx context.Context, msg IncomingMessage) error {
	r.mu.RLock()
	handlers := make([]RouteHandler, len(r.handlers))
	copy(handlers, r.handlers)
	r.mu.RUnlock()

	for _, h := range handlers {
		if matchPattern(h.Pattern, msg) {
			if err := h.Handler(ctx, msg); err != nil {
				r.logger.Error("handler error",
					"provider", msg.ProviderName,
					"chat", msg.ChatID,
					"error", err)
				// Continue to other handlers
			}
		}
	}
	return nil
}

// matchPattern checks if a message matches a route pattern.
func matchPattern(pattern RoutePattern, msg IncomingMessage) bool {
	// Check provider filter
	if len(pattern.Providers) > 0 {
		found := false
		for _, p := range pattern.Providers {
			if p == msg.ProviderName {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	// Check chat type filter
	if len(pattern.ChatTypes) > 0 {
		found := false
		for _, ct := range pattern.ChatTypes {
			if ct == msg.ChatType {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	// Check prefix filter
	if pattern.Prefix != "" {
		if len(msg.Content) < len(pattern.Prefix) {
			return false
		}
		if msg.Content[:len(pattern.Prefix)] != pattern.Prefix {
			return false
		}
	}

	return true
}

// All returns a pattern that matches all messages.
func All() RoutePattern {
	return RoutePattern{}
}

// FromProviders returns a pattern that matches messages from specific providers.
func FromProviders(providers ...string) RoutePattern {
	return RoutePattern{Providers: providers}
}

// DMOnly returns a pattern that matches only DM messages.
func DMOnly() RoutePattern {
	return RoutePattern{ChatTypes: []ChatType{ChatTypeDM}}
}

// GroupOnly returns a pattern that matches only group messages.
func GroupOnly() RoutePattern {
	return RoutePattern{ChatTypes: []ChatType{ChatTypeGroup}}
}

// containsURL checks if text contains a URL.
func containsURL(text string) bool {
	// Simple check for common URL patterns
	patterns := []string{"http://", "https://", "www."}
	for _, p := range patterns {
		if len(text) >= len(p) {
			for i := 0; i <= len(text)-len(p); i++ {
				if text[i:i+len(p)] == p {
					return true
				}
			}
		}
	}
	return false
}
