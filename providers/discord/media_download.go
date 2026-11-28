package discord

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/plexusone/omnichat/provider"
)

// DefaultMaxMediaBytes is the largest attachment the provider downloads by
// default.
const DefaultMaxMediaBytes int64 = 20 << 20

// mediaDownloadTimeout bounds one attachment download.
const mediaDownloadTimeout = 30 * time.Second

// downloadable reports whether handlers read media of type t, so the
// provider fetches its bytes: images, audio and voice messages.
func downloadable(t provider.MediaType) bool {
	switch t {
	case provider.MediaTypeImage, provider.MediaTypeAudio, provider.MediaTypeVoice:
		return true
	default:
		return false
	}
}

// downloadMedia fills in the Data of each downloadable attachment within
// the size limit. An attachment it cannot fetch keeps its URL only, so the
// message is still delivered.
func (p *Provider) downloadMedia(ctx context.Context, media []provider.Media) {
	if p.maxMediaBytes < 0 {
		return
	}
	for i := range media {
		m := &media[i]
		if len(m.Data) > 0 || m.URL == "" || !downloadable(m.Type) {
			continue
		}
		data, err := p.fetchAttachment(ctx, m.URL)
		if err != nil {
			p.logger.Warn("discord attachment download failed",
				"type", string(m.Type), "filename", m.Filename, "error", err)
			continue
		}
		m.Data = data
	}
}

// fetchAttachment downloads an attachment's bytes, up to the size limit.
func (p *Provider) fetchAttachment(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return nil, fmt.Errorf("attachment URL is not https")
	}
	ctx, cancel := context.WithTimeout(ctx, mediaDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			p.logger.Debug("closing attachment body", "error", cerr)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("attachment download answered %d", resp.StatusCode)
	}
	if resp.ContentLength > p.maxMediaBytes {
		return nil, fmt.Errorf("attachment is %d bytes, over the %d limit", resp.ContentLength, p.maxMediaBytes)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, p.maxMediaBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > p.maxMediaBytes {
		return nil, fmt.Errorf("attachment is over the %d-byte limit", p.maxMediaBytes)
	}
	return data, nil
}
