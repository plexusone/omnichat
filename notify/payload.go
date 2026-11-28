package notify

import (
	"encoding/json"
	"strings"
)

// discordContentLimit is the most characters Discord accepts in a
// message's content.
const discordContentLimit = 2000

// levelMark prefixes a notice's title by its level.
func levelMark(l Level) string {
	switch l {
	case LevelCritical:
		return "[CRITICAL] "
	case LevelWarning:
		return "[WARNING] "
	default:
		return ""
	}
}

// slackEscape escapes the characters Slack's mrkdwn treats as markup, so
// text cannot form links or mentions such as <!channel>.
var slackEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// slackPayload is a Slack incoming webhook message: mrkdwn text, with
// mentions and links in the notice escaped.
func slackPayload(n Notice) ([]byte, error) {
	var b strings.Builder
	b.WriteString("*" + slackEscape.Replace(levelMark(n.Level)+n.Title) + "*")
	if n.Text != "" {
		b.WriteString("\n" + slackEscape.Replace(n.Text))
	}
	for _, f := range n.Fields {
		b.WriteString("\n*" + slackEscape.Replace(f.Name) + ":* " + slackEscape.Replace(f.Value))
	}
	return json.Marshal(map[string]any{"text": b.String(), "mrkdwn": true})
}

// discordEscape escapes Discord's markdown, so text cannot change the
// message's formatting.
var discordEscape = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`,
)

// discordPayload is a Discord webhook message. allowed_mentions is empty,
// so no text in the notice can ping anyone.
func discordPayload(n Notice) ([]byte, error) {
	var b strings.Builder
	b.WriteString("**" + discordEscape.Replace(levelMark(n.Level)+n.Title) + "**")
	if n.Text != "" {
		b.WriteString("\n" + discordEscape.Replace(n.Text))
	}
	for _, f := range n.Fields {
		b.WriteString("\n**" + discordEscape.Replace(f.Name) + ":** " + discordEscape.Replace(f.Value))
	}
	content := b.String()
	if r := []rune(content); len(r) > discordContentLimit {
		content = string(r[:discordContentLimit-1]) + "…"
	}
	return json.Marshal(map[string]any{
		"content":          content,
		"allowed_mentions": map[string]any{"parse": []string{}},
	})
}

// genericField and genericNotice are the JSON a generic webhook receives.
type genericField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type genericNotice struct {
	Title  string         `json:"title"`
	Text   string         `json:"text,omitempty"`
	Level  Level          `json:"level"`
	Fields []genericField `json:"fields,omitempty"`
}

func genericPayload(n Notice) ([]byte, error) {
	g := genericNotice{Title: n.Title, Text: n.Text, Level: n.Level}
	for _, f := range n.Fields {
		g.Fields = append(g.Fields, genericField(f))
	}
	return json.Marshal(g)
}
