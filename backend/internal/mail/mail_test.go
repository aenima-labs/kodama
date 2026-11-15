package mail

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// fakeSMTP accepts one plaintext SMTP session and returns what it received.
// It offers neither STARTTLS nor AUTH.
func fakeSMTP(t *testing.T) (host string, port int, got <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		say("220 fake ESMTP")
		var envelope, data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"):
				envelope.WriteString(strings.TrimSpace(line) + "\n")
				say("250-fake")
				say("250 8BITMIME")
			case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
				envelope.WriteString(strings.TrimSpace(line) + "\n")
				say("250 ok")
			case cmd == "DATA":
				say("354 go ahead")
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					data.WriteString(strings.TrimPrefix(l, "."))
				}
				say("250 queued")
			case cmd == "QUIT":
				say("221 bye")
				out <- envelope.String() + "\n" + data.String()
				return
			default:
				say("502 unknown")
			}
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, out
}

func TestSendDeliversMultipartMessage(t *testing.T) {
	host, port, got := fakeSMTP(t)
	s, err := NewSMTP(SMTPConfig{Host: host, Port: port, From: "Kodama <invites@kodama.house>", ReplyTo: "hello@aenimalabs.com"})
	if err != nil {
		t.Fatal(err)
	}
	png := bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 50)
	err = s.Send(context.Background(), Message{
		To:      "kaisa@example.com",
		ToName:  "Kaisa Kaarnisto ♥",
		Subject: "Aina invited you to Kodama",
		Text:    "Open https://example.com/l/enroll/abc",
		HTML:    `<p>Open <a href="https://example.com/l/enroll/abc">the link</a></p><img src="cid:tree@kodama.house">`,
		Inline:  []Inline{{ContentID: "tree@kodama.house", Filename: "tree.png", ContentType: "image/png", Data: png}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var raw string
	select {
	case raw = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("fake server got nothing")
	}
	envelope, data, _ := strings.Cut(raw, "\n\n")
	for _, want := range []string{"EHLO kodama.house", "MAIL FROM:<invites@kodama.house>", "RCPT TO:<kaisa@example.com>"} {
		if !strings.Contains(envelope, want) {
			t.Errorf("envelope lacks %q:\n%s", want, envelope)
		}
	}

	msg, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	subject, _ := dec.DecodeHeader(msg.Header.Get("Subject"))
	if subject != "Aina invited you to Kodama" {
		t.Errorf("subject %q", subject)
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || to[0].Name != "Kaisa Kaarnisto ♥" || to[0].Address != "kaisa@example.com" {
		t.Errorf("to %v %v", to, err)
	}
	if rt := msg.Header.Get("Reply-To"); !strings.Contains(rt, "hello@aenimalabs.com") {
		t.Errorf("reply-to %q", rt)
	}
	if !strings.HasSuffix(msg.Header.Get("Message-ID"), "@kodama.house>") {
		t.Errorf("message-id %q", msg.Header.Get("Message-ID"))
	}

	mt, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if mt != "multipart/alternative" {
		t.Fatalf("content-type %q", mt)
	}
	alt := multipart.NewReader(msg.Body, params["boundary"])
	text, err := alt.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(text)
	if !strings.Contains(string(body), "https://example.com/l/enroll/abc") {
		t.Errorf("text part %q", body)
	}
	related, err := alt.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ = mime.ParseMediaType(related.Header.Get("Content-Type"))
	if mt != "multipart/related" {
		t.Fatalf("second part %q", mt)
	}
	rel := multipart.NewReader(related, params["boundary"])
	html, err := rel.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	// multipart.Reader decodes quoted-printable itself.
	hb, _ := io.ReadAll(html)
	if !strings.Contains(string(hb), `src="cid:tree@kodama.house"`) {
		t.Errorf("html part %q", hb)
	}
	img, err := rel.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if img.Header.Get("Content-ID") != "<tree@kodama.house>" || img.Header.Get("Content-Type") != "image/png" {
		t.Errorf("image headers %v", img.Header)
	}
}

func TestSendRefusesCredentialsWithoutTLS(t *testing.T) {
	host, port, _ := fakeSMTP(t)
	s, err := NewSMTP(SMTPConfig{Host: host, Port: port, Username: "u", Password: "p", From: "invites@kodama.house"})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Send(context.Background(), Message{To: "a@example.com", Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("want a STARTTLS refusal, got %v", err)
	}
}

func TestBuildStripsHeaderInjection(t *testing.T) {
	from, _ := mail.ParseAddress("invites@kodama.house")
	to, _ := mail.ParseAddress("a@example.com")
	raw, err := Build(from, nil, to, Message{Subject: "hi\r\nBcc: evil@example.com", Text: "body"}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Fatalf("injected Bcc header: %q", msg.Header.Get("Bcc"))
	}
	body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if string(body) != "body" {
		t.Fatalf("body %q", body)
	}
}

func TestNewSMTPValidates(t *testing.T) {
	if _, err := NewSMTP(SMTPConfig{From: "invites@kodama.house"}); err == nil {
		t.Error("missing host accepted")
	}
	if _, err := NewSMTP(SMTPConfig{Host: "h", From: "not an address"}); err == nil {
		t.Error("bad from accepted")
	}
	s, err := NewSMTP(SMTPConfig{Host: "h", From: "Kodama <invites@kodama.house>"})
	if err != nil || s.cfg.Port != 587 {
		t.Errorf("default port: %v %v", s, err)
	}
}
