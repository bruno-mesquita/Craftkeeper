package discord

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

const webhookPath = "/api/webhooks/123/secret-token"

type request struct {
	method, path, query string
	body                webhookMessage
}

func fakeDiscord(t *testing.T, status int, response string) (*Webhook, *[]request) {
	t.Helper()
	var got []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m webhookMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Errorf("body: %v", err)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content type = %q", ct)
		}
		got = append(got, request{r.Method, r.URL.Path, r.URL.RawQuery, m})
		w.WriteHeader(status)
		io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return NewWebhook(srv.URL + webhookPath), &got
}

var board = domain.StatusBoard{
	UpdatedAt: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
	Servers: []domain.BoardServer{
		{Name: "Survival", Game: "Fabric 1.21.1", Address: "mc.example.com:25601", State: domain.BoardOnline,
			Players: &domain.OnlinePlayers{Online: 2, Max: 20}},
		{Name: "Loading", Game: "Forge 1.20.1", Address: "mc.example.com:25602", State: domain.BoardStarting},
		{Name: "Old", Game: "Vanilla 1.8.9", State: domain.BoardOffline},
	},
}

func TestCreate(t *testing.T) {
	w, got := fakeDiscord(t, http.StatusOK, `{"id":"1180000000000000001","content":""}`)
	id, err := w.Create(context.Background(), board)
	if err != nil || id != "1180000000000000001" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	r := (*got)[0]
	if r.method != http.MethodPost || r.path != webhookPath || r.query != "wait=true" {
		t.Fatalf("request = %s %s?%s", r.method, r.path, r.query)
	}
	e := r.body.Embeds[0]
	want := "🟢 **Survival** · 2/20 online\nFabric 1.21.1 · `mc.example.com:25601`\n\n" +
		"🟡 **Loading** · starting\nForge 1.20.1 · `mc.example.com:25602`\n\n" +
		"🔴 **Old** · offline\nVanilla 1.8.9"
	if e.Description != want || e.Color != colorOnline || e.Timestamp != "2026-12-11T12:00:00Z" {
		t.Fatalf("embed = %+v", e)
	}
	if r.body.AllowedMentions.Parse == nil || len(r.body.AllowedMentions.Parse) != 0 {
		t.Fatalf("allowed_mentions = %+v", r.body.AllowedMentions)
	}
}

func TestAsleepEntry(t *testing.T) {
	got := serverEntry(domain.BoardServer{Name: "Create", Game: "Create Astral 2.1.5b", Address: "mc.example.com:25606",
		State: domain.BoardAsleep})
	want := "💤 **Create** · asleep · join to wake it\nCreate Astral 2.1.5b · `mc.example.com:25606`\n\n"
	if got != want {
		t.Fatalf("entry = %q, want %q", got, want)
	}
}

func TestCreateRejectsBadID(t *testing.T) {
	w, _ := fakeDiscord(t, http.StatusOK, `{"id":"../x"}`)
	if _, err := w.Create(context.Background(), board); err == nil {
		t.Fatal("bad id accepted")
	}
}

func TestEdit(t *testing.T) {
	w, got := fakeDiscord(t, http.StatusOK, `{}`)
	if err := w.Edit(context.Background(), "42", domain.StatusBoard{}); err != nil {
		t.Fatal(err)
	}
	r := (*got)[0]
	if r.method != http.MethodPatch || r.path != webhookPath+"/messages/42" {
		t.Fatalf("request = %s %s", r.method, r.path)
	}
	if e := r.body.Embeds[0]; e.Description != "No servers yet." || e.Color != colorOffline || e.Timestamp != "" {
		t.Fatalf("embed = %+v", e)
	}

	// A stored ID that is not a snowflake never reaches the URL.
	if err := w.Edit(context.Background(), "1/../../x", board); !errors.Is(err, domain.ErrNotFound) || len(*got) != 1 {
		t.Fatalf("err = %v, requests = %d", err, len(*got))
	}
}

func TestErrors(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusNotFound:        domain.ErrNotFound,
		http.StatusTooManyRequests: domain.ErrRateLimited,
	} {
		w, _ := fakeDiscord(t, status, `{}`)
		if err := w.Edit(context.Background(), "42", board); !errors.Is(err, want) {
			t.Errorf("%d: err = %v", status, err)
		}
	}
	w, _ := fakeDiscord(t, http.StatusUnauthorized, `{}`)
	if err := w.Edit(context.Background(), "42", board); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("err = %v", err)
	}

	// Network errors never repeat the URL, which holds the token.
	w = NewWebhook("http://127.0.0.1:1" + webhookPath)
	if _, err := w.Create(context.Background(), board); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("err = %v", err)
	}
}

func TestMessageEscapesAndTruncates(t *testing.T) {
	m := message(domain.StatusBoard{Servers: []domain.BoardServer{
		{Name: "*bold* @everyone", Game: "x_y", State: domain.BoardOffline},
	}})
	if d := m.Embeds[0].Description; d != "🔴 **\\*bold\\* @​everyone** · offline\nx\\_y" {
		t.Fatalf("description = %q", d)
	}

	many := make([]domain.BoardServer, 200)
	for i := range many {
		many[i] = domain.BoardServer{Name: strings.Repeat("n", 48), Game: "Fabric 1.21.1",
			Address: "mc.example.com:25601", State: domain.BoardOffline}
	}
	d := message(domain.StatusBoard{Servers: many}).Embeds[0].Description
	if len(d) > 4096 || !strings.Contains(d, "more") {
		t.Fatalf("description: %d bytes", len(d))
	}
}
