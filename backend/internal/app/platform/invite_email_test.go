package platform

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/mail"
	"github.com/google/uuid"
)

func TestInviteEmailCopy(t *testing.T) {
	expires := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	link := "https://dev.listener.kodama.house/l/enroll/0fe1a234"
	for _, tc := range []struct {
		name     string
		in       inviteEmail
		subject  string
		greeting string
		action   string
	}{
		{"donor", inviteEmail{Role: "donor", DonorName: "Aina Kaarnisto"},
			"Your invitation to Kodama", "Dear Aina Kaarnisto,", "Begin with Kodama"},
		{"named listener", inviteEmail{Role: "listener", DonorName: "Aina Kaarnisto", ListenerName: "Kaisa"},
			"Aina Kaarnisto invited you to Kodama", "Dear Kaisa,", "Accept the invitation"},
		{"anonymous listener", inviteEmail{Role: "listener", DonorName: "Aina Kaarnisto"},
			"An invitation to hear Aina Kaarnisto’s stories", "Hello,", "Accept the invitation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Link, tc.in.ExpiresAt = link, expires
			m, err := tc.in.message()
			if err != nil {
				t.Fatal(err)
			}
			if m.Subject != tc.subject {
				t.Errorf("subject %q, want %q", m.Subject, tc.subject)
			}
			for _, part := range []struct{ name, body string }{{"text", m.Text}, {"html", m.HTML}} {
				for _, want := range []string{tc.greeting, tc.action, link, "22 November 2026"} {
					if !strings.Contains(part.body, want) {
						t.Errorf("%s part lacks %q", part.name, want)
					}
				}
			}
			if !strings.Contains(m.HTML, `src="cid:`+inviteTreeCID+`"`) {
				t.Error("html does not show the inline tree")
			}
			if !strings.Contains(m.HTML, `<!--[if mso]><table role="presentation" width="560"`) {
				t.Error("html lacks the Outlook width wrapper")
			}
			if len(m.Inline) != 1 || m.Inline[0].ContentID != inviteTreeCID || len(m.Inline[0].Data) == 0 {
				t.Errorf("inline images %+v", m.Inline)
			}
		})
	}
}

func TestInviteEmailEscapesNote(t *testing.T) {
	m, err := inviteEmail{
		Role: "listener", DonorName: "Aina <b>K</b>", ListenerName: "Kaisa",
		Link: "https://x/l/enroll/1", ExpiresAt: time.Now(),
		Note: "Hi Kaisa,\n\n<script>alert(1)</script>\nSee you soon.",
	}.message()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.HTML, "<script>") || strings.Contains(m.HTML, "<b>K</b>") {
		t.Fatal("html part does not escape operator text")
	}
	for _, want := range []string{"Hi Kaisa,", "&lt;script&gt;", "See you soon."} {
		if !strings.Contains(m.HTML, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if !strings.Contains(m.Text, "  > See you soon.") {
		t.Errorf("text part does not quote the note:\n%s", m.Text)
	}
}

type fakeMailer struct {
	mu   sync.Mutex
	sent []mail.Message
	err  error
}

func (f *fakeMailer) Send(_ context.Context, m mail.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

func TestInviteEmailEndpoint(t *testing.T) {
	s, srv, cat := newTestPlatform(t)
	ctx := context.Background()
	s.cfg.Platform.ListenerAppURL = "https://dev.listener.kodama.house"
	s.cfg.Platform.DonorAppURL = "https://dev.donor.kodama.house"

	slug := "mail-" + uuid.NewString()[:8]
	resp, created := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", "test-admin",
		map[string]string{"slug": slug, "display_name": "Aina Kaarnisto"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id := created["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(ctx, id) })

	l, err := cat.CreateListener(ctx, id, "Kaisa", "granddaughter", "test")
	if err != nil {
		t.Fatal(err)
	}
	resp, inv := do(t, http.MethodPost, srv.URL+"/v1/admin/presences/"+id+"/invites", "test-admin",
		map[string]string{"role": "listener", "listener_id": l.ID})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invite: %d %v", resp.StatusCode, inv)
	}
	emailURL := srv.URL + "/v1/admin/invites/" + inv["id"].(string) + "/email"

	// No mailer: the invite says it cannot be emailed, and the endpoint refuses.
	if inv["can_email"] != false {
		t.Fatalf("can_email without a mailer: %v", inv["can_email"])
	}
	resp, _ = do(t, http.MethodPost, emailURL, "test-admin", map[string]string{"to": "kaisa@example.com"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("send without mailer: %d", resp.StatusCode)
	}

	fake := &fakeMailer{}
	s.mailer = fake
	resp, _ = do(t, http.MethodPost, emailURL, "", map[string]string{"to": "kaisa@example.com"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated send: %d", resp.StatusCode)
	}
	resp, _ = do(t, http.MethodPost, emailURL, "test-admin", map[string]string{"to": "not-an-address"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad address: %d", resp.StatusCode)
	}
	resp, _ = do(t, http.MethodPost, emailURL, "test-admin",
		map[string]string{"to": "kaisa@example.com", "note": strings.Repeat("x", maxInviteNote+1)})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("long note: %d", resp.StatusCode)
	}

	resp, view := do(t, http.MethodPost, emailURL, "test-admin",
		map[string]string{"to": " Kaisa <kaisa@example.com> ", "note": "From Aina, with love."})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("send: %d %v", resp.StatusCode, view)
	}
	if view["email"] != "kaisa@example.com" || view["emailed_at"] == nil || view["can_email"] != true {
		t.Fatalf("view after send: %v", view)
	}
	if len(fake.sent) != 1 {
		t.Fatalf("sent %d emails", len(fake.sent))
	}
	m := fake.sent[0]
	if m.To != "kaisa@example.com" || m.ToName != "Kaisa" || m.Subject != "Aina Kaarnisto invited you to Kodama" {
		t.Fatalf("message %q %q %q", m.To, m.ToName, m.Subject)
	}
	if !strings.Contains(m.Text, "https://dev.listener.kodama.house/l/enroll/"+inv["code"].(string)) ||
		!strings.Contains(m.Text, "From Aina, with love.") {
		t.Fatalf("text part:\n%s", m.Text)
	}

	audit, err := cat.ListAudit(ctx, id, 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range audit {
		if a.Action == "invite_emailed" {
			found = true
		}
	}
	if !found {
		t.Error("no invite_emailed audit entry")
	}

	// A provider failure is reported, not recorded.
	fake.err = context.DeadlineExceeded
	resp, _ = do(t, http.MethodPost, emailURL, "test-admin", map[string]string{"to": "other@example.com"})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("provider failure: %d", resp.StatusCode)
	}
	fake.err = nil

	// A revoked link cannot be emailed.
	resp, _ = do(t, http.MethodPost, srv.URL+"/v1/admin/invites/"+inv["id"].(string)+"/revoke", "test-admin", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	resp, _ = do(t, http.MethodPost, emailURL, "test-admin", map[string]string{"to": "kaisa@example.com"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("send revoked: %d", resp.StatusCode)
	}
	if len(fake.sent) != 1 {
		t.Fatalf("sent %d emails after refusals", len(fake.sent))
	}
}
