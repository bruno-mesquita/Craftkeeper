// Package discord posts and edits the status board message through a Discord webhook.
// The webhook URL holds its token, so it never appears in errors or logs.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

const (
	requestTimeout = 15 * time.Second
	maxResponse    = 64 << 10
	userAgent      = "craftkeeper"

	// Discord allows 4096 characters in an embed description; the rest stays as margin.
	maxDescription = 4000

	colorOnline  = 0x57f287
	colorOffline = 0x99aab5
)

// messageIDRE matches a Discord snowflake.
var messageIDRE = regexp.MustCompile(`^[0-9]{1,20}$`)

type Webhook struct {
	client *http.Client
	url    string // https://discord.com/api/webhooks/{id}/{token}, validated by config
}

func NewWebhook(webhookURL string) *Webhook {
	return &Webhook{
		client: &http.Client{
			Timeout: requestTimeout,
			// The webhook API never redirects; following one could leak the body elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		url: strings.TrimSuffix(webhookURL, "/"),
	}
}

// Create posts the board and returns the new message's ID.
func (w *Webhook) Create(ctx context.Context, b domain.StatusBoard) (string, error) {
	body, err := w.do(ctx, http.MethodPost, w.url+"?wait=true", b)
	if err != nil {
		return "", err
	}
	var msg struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &msg); err != nil || !messageIDRE.MatchString(msg.ID) {
		return "", errors.New("discord: unexpected response to the webhook post")
	}
	return msg.ID, nil
}

// Edit replaces the content of a message the webhook posted. A message that no longer exists
// is domain.ErrNotFound.
func (w *Webhook) Edit(ctx context.Context, messageID string, b domain.StatusBoard) error {
	if !messageIDRE.MatchString(messageID) {
		return domain.ErrNotFound
	}
	_, err := w.do(ctx, http.MethodPatch, w.url+"/messages/"+messageID, b)
	return err
}

func (w *Webhook) do(ctx context.Context, method, target string, b domain.StatusBoard) ([]byte, error) {
	payload, err := json.Marshal(message(b))
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("discord: invalid webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := w.client.Do(req)
	if err != nil {
		// *url.Error repeats the URL, token included: keep only the cause.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return nil, fmt.Errorf("discord: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("discord: %w", err)
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return body, nil
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("discord: %w", domain.ErrNotFound)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("discord: %w", domain.ErrRateLimited)
	default:
		return nil, fmt.Errorf("discord: webhook answered %d", resp.StatusCode)
	}
}

type embed struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Color       int    `json:"color"`
	Timestamp   string `json:"timestamp,omitempty"`
}

// allowedMentions with an empty Parse disables every ping: names come from the panel, but
// nothing they contain may notify anyone.
type allowedMentions struct {
	Parse []string `json:"parse"`
}

type webhookMessage struct {
	Content         string          `json:"content"`
	Embeds          []embed         `json:"embeds"`
	AllowedMentions allowedMentions `json:"allowed_mentions"`
}

// message renders the board as one embed: a line pair per server, the embed timestamp telling
// players when it was last refreshed (it stops moving when the panel is down).
func message(b domain.StatusBoard) webhookMessage {
	var desc strings.Builder
	color := colorOffline
	for i, s := range b.Servers {
		entry := serverEntry(s)
		if desc.Len()+len(entry) > maxDescription {
			fmt.Fprintf(&desc, "…and %d more", len(b.Servers)-i)
			break
		}
		desc.WriteString(entry)
		if s.State == domain.BoardOnline {
			color = colorOnline
		}
	}
	if len(b.Servers) == 0 {
		desc.WriteString("No servers yet.")
	}
	m := webhookMessage{Embeds: []embed{{
		Title:       "Minecraft servers",
		Description: strings.TrimSpace(desc.String()),
		Color:       color,
	}}}
	if !b.UpdatedAt.IsZero() {
		m.Embeds[0].Timestamp = b.UpdatedAt.UTC().Format(time.RFC3339)
	}
	m.AllowedMentions.Parse = []string{}
	return m
}

func serverEntry(s domain.BoardServer) string {
	icon, status := "🔴", "offline"
	switch s.State {
	case domain.BoardOnline:
		icon, status = "🟢", "online"
		if s.Players != nil {
			status = strconv.Itoa(s.Players.Online) + "/" + strconv.Itoa(s.Players.Max) + " online"
		}
	case domain.BoardStarting:
		icon, status = "🟡", "starting"
	case domain.BoardAsleep:
		icon, status = "💤", "asleep · join to wake it"
	}
	line := icon + " **" + escape(s.Name) + "** · " + status
	detail := escape(s.Game)
	if s.Address != "" {
		detail += " · `" + strings.ReplaceAll(s.Address, "`", "") + "`"
	}
	return line + "\n" + detail + "\n\n"
}

// markdownEscaper neutralizes Discord markdown in names, so they show as typed.
var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, `*`, `\*`, `_`, `\_`, "~", `\~`, "`", "\\`", `|`, `\|`, `>`, `\>`, `#`, `\#`,
	`[`, `\[`, `]`, `\]`, `(`, `\(`, `)`, `\)`, `<`, `\<`, `@`, "@​", "\n", " ",
)

func escape(s string) string { return markdownEscaper.Replace(s) }
