package platform

import (
	"bytes"
	"context"
	"embed"
	"errors"
	htmltemplate "html/template"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode/utf8"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/mail"
)

//go:embed inviteemail
var inviteEmailFS embed.FS

var (
	inviteHTML = htmltemplate.Must(htmltemplate.New("invite.html.tmpl").Funcs(htmltemplate.FuncMap{
		// Desktop Outlook ignores max-width; a fixed-width table that only it
		// reads keeps the card at 560px there. html/template strips comments
		// written in the template itself, so these come from code.
		"msoOpen": func() htmltemplate.HTML {
			return `<!--[if mso]><table role="presentation" width="560" align="center" cellpadding="0" cellspacing="0" border="0"><tr><td><![endif]-->`
		},
		"msoClose": func() htmltemplate.HTML { return `<!--[if mso]></td></tr></table><![endif]-->` },
	}).ParseFS(inviteEmailFS, "inviteemail/invite.html.tmpl"))
	inviteText = texttemplate.Must(texttemplate.ParseFS(inviteEmailFS, "inviteemail/invite.txt.tmpl"))
	inviteTree = mustRead(inviteEmailFS, "inviteemail/tree_gold.png")
)

const (
	inviteTreeCID = "tree@kodama.house"
	// maxInviteNote bounds the operator's personal note, in characters.
	maxInviteNote = 2000
)

func mustRead(fs embed.FS, name string) []byte {
	b, err := fs.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return b
}

// newMailer returns the invite-email sender, or nil when no SMTP host is
// configured.
func newMailer(p config.PlatformConfig) (mail.Sender, error) {
	if p.SMTPHost == "" {
		return nil, nil
	}
	m, err := mail.NewSMTP(mail.SMTPConfig{
		Host: p.SMTPHost, Port: p.SMTPPort,
		Username: p.SMTPUsername, Password: p.SMTPPassword,
		From: p.MailFrom, ReplyTo: p.MailReplyTo,
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// inviteEmail is what an invite email says. ListenerName is empty for the
// donor and for an anonymous listener link.
type inviteEmail struct {
	Role         string
	DonorName    string
	ListenerName string
	Link         string
	Note         string
	ExpiresAt    time.Time
}

// inviteEmailView is the data the templates render.
type inviteEmailView struct {
	Subject    string
	Preheader  string
	Greeting   string
	Body       []string
	Note       []string
	Action     string
	HowItWorks string
	Link       string
	TreeCID    string
}

func (e inviteEmail) view() inviteEmailView {
	v := inviteEmailView{
		Link:    e.Link,
		TreeCID: inviteTreeCID,
		Note:    paragraphs(e.Note),
		HowItWorks: "Open it on the phone or computer you will use for Kodama. It saves a passkey there, " +
			"so you can come back without a password. The link works once and expires on " +
			e.ExpiresAt.UTC().Format("2 January 2006") + ".",
	}
	donor := e.DonorName
	switch {
	case e.Role == "donor":
		v.Subject = "Your invitation to Kodama"
		v.Preheader = "Kodama is ready to begin recording your stories."
		v.Greeting = "Dear " + donor + ","
		v.Body = []string{
			"Kodama is ready to begin. It is a voice companion that asks about your life, your stories " +
				"and the way you see things, in conversations at your own pace.",
			"What you tell it is kept for the people you choose. Later they can ask Kodama about it, " +
				"and it answers only from what you said.",
		}
		v.Action = "Begin with Kodama"
	case e.ListenerName != "":
		v.Subject = donor + " invited you to Kodama"
		v.Preheader = "An invitation to hear " + donor + "’s stories."
		v.Greeting = "Dear " + e.ListenerName + ","
		v.Body = []string{
			donor + " has recorded stories with Kodama and would like you to be able to hear them.",
			listenerAbout(donor),
		}
		v.Action = "Accept the invitation"
	default:
		v.Subject = "An invitation to hear " + donor + "’s stories"
		v.Preheader = v.Subject + "."
		v.Greeting = "Hello,"
		v.Body = []string{
			"You are invited to talk with Kodama about " + donor + "’s stories.",
			listenerAbout(donor),
		}
		v.Action = "Accept the invitation"
	}
	return v
}

func listenerAbout(donor string) string {
	return "Kodama is a voice companion. Ask it anything: it answers only from what " + donor +
		" told it, tells you where each answer comes from, and says so when something was never talked about."
}

// paragraphs splits free text on blank lines and line breaks, dropping
// empty lines.
func paragraphs(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// message renders the email. To is left for the caller.
func (e inviteEmail) message() (mail.Message, error) {
	v := e.view()
	var html, text bytes.Buffer
	if err := inviteHTML.Execute(&html, v); err != nil {
		return mail.Message{}, err
	}
	if err := inviteText.Execute(&text, v); err != nil {
		return mail.Message{}, err
	}
	return mail.Message{
		Subject: v.Subject,
		Text:    text.String(),
		HTML:    html.String(),
		Inline: []mail.Inline{{
			ContentID: inviteTreeCID, Filename: "kodama.png", ContentType: "image/png", Data: inviteTree,
		}},
	}, nil
}

// handleInviteEmail emails an open invite's enrollment link.
//
//	POST /v1/admin/invites/{id}/email — {to, note?}
func (s *Server) handleInviteEmail(w http.ResponseWriter, r *http.Request) {
	if s.mailer == nil {
		writeError(w, http.StatusServiceUnavailable, "email is not set up on this environment (platform.smtp_host)")
		return
	}
	var req struct {
		To   string `json:"to"`
		Note string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	addr, err := netmail.ParseAddress(strings.TrimSpace(req.To))
	if err != nil {
		writeError(w, http.StatusBadRequest, "not an email address: "+req.To)
		return
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > maxInviteNote {
		writeError(w, http.StatusBadRequest, "the note is longer than 2000 characters")
		return
	}

	ctx := r.Context()
	inv, err := s.cat.GetInvite(ctx, r.PathValue("id"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "invite not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if inv.Status != catalog.InvitePending || !inv.ExpiresAt.After(time.Now()) {
		writeError(w, http.StatusConflict, "this link is no longer open; create a new one")
		return
	}
	link := s.inviteView(inv).EnrollURL
	if link == "" {
		writeError(w, http.StatusConflict, "this environment has no "+inv.Role+" app URL, so there is no link to email")
		return
	}
	p, err := s.cat.GetPresence(ctx, inv.PresenceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(p.DisplayName) == "" {
		writeError(w, http.StatusConflict, "give the presence a display name first; the email uses it")
		return
	}
	e := inviteEmail{Role: inv.Role, DonorName: p.DisplayName, Link: link, Note: note, ExpiresAt: inv.ExpiresAt}
	if inv.ListenerID != "" {
		l, err := s.cat.GetListener(ctx, inv.ListenerID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		e.ListenerName = l.DisplayName
	}

	msg, err := e.message()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "render email: "+err.Error())
		return
	}
	msg.To = addr.Address
	msg.ToName = e.ListenerName
	if inv.Role == "donor" {
		msg.ToName = e.DonorName
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := s.mailer.Send(sendCtx, msg); err != nil {
		slog.Warn("invite email failed", "invite", inv.ID, "err", err)
		writeError(w, http.StatusBadGateway, "could not send the email: "+err.Error())
		return
	}

	op := operatorFrom(r).Email
	updated, err := s.cat.MarkInviteEmailed(ctx, inv.ID, addr.Address)
	if err != nil {
		// Sent, but the link was revoked or used meanwhile. Report what is stored.
		slog.Warn("invite emailed but not recorded", "invite", inv.ID, "err", err)
		updated = inv
	}
	s.audit(ctx, inv.PresenceID, op, "invite_emailed", map[string]string{
		"role": inv.Role, "invite_id": inv.ID, "listener_id": inv.ListenerID, "to": addr.Address,
	})
	slog.Info("invite emailed", "invite", inv.ID, "role", inv.Role, "by", op)
	writeJSON(w, http.StatusOK, s.inviteView(updated))
}
