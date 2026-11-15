// Package mail sends transactional email over SMTP. It is provider-neutral:
// any service with an SMTP endpoint works (Resend, Postmark, SES, Google
// Workspace relay), and Mailpit stands in for one on the laptop stack.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// Inline is an image the HTML part shows through cid:<ContentID>. Inline
// images display without the recipient allowing remote images.
type Inline struct {
	ContentID   string
	Filename    string
	ContentType string
	Data        []byte
}

// Message is one email to one recipient. Text is the plain-text part and is
// required; HTML is optional and travels as an alternative to it.
type Message struct {
	To      string
	ToName  string
	Subject string
	Text    string
	HTML    string
	Inline  []Inline
}

// Sender delivers a Message.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SMTPConfig is where and as whom to send. Port 465 is implicit TLS; any
// other port upgrades with STARTTLS when the server offers it, and refuses
// to send credentials if it does not.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender, "Kodama <invites@kodama.house>".
	From string
	// ReplyTo, when set, is where a recipient's reply goes.
	ReplyTo string
}

// SMTP is a Sender that opens one SMTP connection per message.
type SMTP struct {
	cfg     SMTPConfig
	from    *mail.Address
	replyTo *mail.Address
}

// NewSMTP checks cfg and returns a sender for it.
func NewSMTP(cfg SMTPConfig) (*SMTP, error) {
	if cfg.Host == "" {
		return nil, errors.New("mail: smtp host is required")
	}
	if cfg.Port == 0 {
		cfg.Port = 587
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("mail: from address %q: %w", cfg.From, err)
	}
	s := &SMTP{cfg: cfg, from: from}
	if cfg.ReplyTo != "" {
		if s.replyTo, err = mail.ParseAddress(cfg.ReplyTo); err != nil {
			return nil, fmt.Errorf("mail: reply-to address %q: %w", cfg.ReplyTo, err)
		}
	}
	return s, nil
}

// Send delivers m. It gives up after 30 seconds or when ctx ends.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	to, err := mail.ParseAddress(m.To)
	if err != nil {
		return fmt.Errorf("mail: recipient %q: %w", m.To, err)
	}
	to.Name = m.ToName
	raw, err := Build(s.from, s.replyTo, to, m, time.Now())
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("mail: connect %s: %w", addr, err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	tlsConfig := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}
	if s.cfg.Port == 465 {
		tc := tls.Client(conn, tlsConfig)
		if err := tc.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("mail: tls %s: %w", addr, err)
		}
		conn = tc
	}

	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return fmt.Errorf("mail: greeting from %s: %w", addr, err)
	}
	defer c.Close()
	if err := c.Hello(helloName(s.from.Address)); err != nil {
		return fmt.Errorf("mail: hello: %w", err)
	}
	if _, isTLS := conn.(*tls.Conn); !isTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsConfig); err != nil {
				return fmt.Errorf("mail: starttls: %w", err)
			}
		} else if s.cfg.Username != "" {
			return fmt.Errorf("mail: %s offers no STARTTLS; not sending credentials in the clear", addr)
		}
	}
	if s.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return fmt.Errorf("mail: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to.Address); err != nil {
		return fmt.Errorf("mail: RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: DATA: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return fmt.Errorf("mail: write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: send: %w", err)
	}
	_ = c.Quit()
	return nil
}

// helloName is the EHLO name: the sender's domain, which providers accept
// more readily than the default "localhost".
func helloName(addr string) string {
	if at := strings.LastIndexByte(addr, '@'); at >= 0 && at < len(addr)-1 {
		return addr[at+1:]
	}
	return "localhost"
}

// Build renders m as an RFC 5322 message with CRLF line endings: a
// multipart/alternative of the text part and, when there is HTML, a
// multipart/related of the HTML part and its inline images.
func Build(from, replyTo, to *mail.Address, m Message, now time.Time) ([]byte, error) {
	if strings.TrimSpace(m.Text) == "" {
		return nil, errors.New("mail: message has no text part")
	}
	var buf bytes.Buffer
	header := func(k, v string) {
		buf.WriteString(k + ": " + stripCRLF(v) + "\r\n")
	}
	header("From", from.String())
	header("To", to.String())
	if replyTo != nil {
		header("Reply-To", replyTo.String())
	}
	header("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", "<"+randomID()+"@"+helloName(from.Address)+">")
	header("MIME-Version", "1.0")

	if m.HTML == "" {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		buf.WriteString("\r\n")
		if err := writeQP(&buf, m.Text); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	alt := multipart.NewWriter(&buf)
	header("Content-Type", `multipart/alternative; boundary="`+alt.Boundary()+`"`)
	buf.WriteString("\r\n")

	text, err := alt.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return nil, err
	}
	if err := writeQP(text, m.Text); err != nil {
		return nil, err
	}

	var related bytes.Buffer
	rel := multipart.NewWriter(&related)
	relPart, err := alt.CreatePart(textproto.MIMEHeader{
		"Content-Type": {`multipart/related; type="text/html"; boundary="` + rel.Boundary() + `"`},
	})
	if err != nil {
		return nil, err
	}
	html, err := rel.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/html; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return nil, err
	}
	if err := writeQP(html, m.HTML); err != nil {
		return nil, err
	}
	for _, img := range m.Inline {
		part, err := rel.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {img.ContentType},
			"Content-Transfer-Encoding": {"base64"},
			"Content-ID":                {"<" + img.ContentID + ">"},
			"Content-Disposition":       {`inline; filename="` + img.Filename + `"`},
		})
		if err != nil {
			return nil, err
		}
		if err := writeBase64(part, img.Data); err != nil {
			return nil, err
		}
	}
	if err := rel.Close(); err != nil {
		return nil, err
	}
	if _, err := relPart.Write(related.Bytes()); err != nil {
		return nil, err
	}
	if err := alt.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeQP(w interface{ Write([]byte) (int, error) }, s string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(s)); err != nil {
		return err
	}
	return qp.Close()
}

func writeBase64(w interface{ Write([]byte) (int, error) }, data []byte) error {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		if _, err := w.Write([]byte(enc[:76] + "\r\n")); err != nil {
			return err
		}
		enc = enc[76:]
	}
	_, err := w.Write([]byte(enc + "\r\n"))
	return err
}

func stripCRLF(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
