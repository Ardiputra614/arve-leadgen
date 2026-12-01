// Package mailer mengirim email transaksional ke klien (link portal, laporan + lampiran CSV).
package mailer

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type Attachment struct {
	Name, ContentType string
	Data              []byte
}

type Mailer interface {
	Enabled() bool
	Send(to, subject, body string, att *Attachment) error
}

type SMTP struct {
	Host, User, Pass, From string
	Port                   int
}

var ErrDisabled = errors.New("email belum dikonfigurasi")

func (m *SMTP) Enabled() bool { return m != nil && m.Host != "" && m.From != "" }

func (m *SMTP) Send(to, subject, body string, att *Attachment) error {
	if !m.Enabled() {
		return ErrDisabled
	}
	if strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return errors.New("header email tidak valid")
	}
	msg, err := Build(m.From, to, subject, body, att, time.Now())
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	var auth smtp.Auth
	if m.User != "" {
		auth = smtp.PlainAuth("", m.User, m.Pass, m.Host)
	}
	return smtp.SendMail(addr, auth, extractAddr(m.From), []string{to}, msg)
}

// Build menyusun pesan MIME (teks + lampiran opsional).
func Build(from, to, subject, body string, att *Attachment, now time.Time) ([]byte, error) {
	var b bytes.Buffer
	hdr := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	hdr("From", from)
	hdr("To", to)
	hdr("Subject", mime.QEncoding.Encode("utf-8", subject))
	hdr("Date", now.Format(time.RFC1123Z))
	hdr("MIME-Version", "1.0")
	if att == nil {
		hdr("Content-Type", `text/plain; charset="utf-8"`)
		hdr("Content-Transfer-Encoding", "base64")
		b.WriteString("\r\n")
		writeB64(&b, []byte(body))
		return b.Bytes(), nil
	}
	rb := make([]byte, 12)
	_, _ = rand.Read(rb)
	boundary := "lg-" + hex.EncodeToString(rb)
	hdr("Content-Type", `multipart/mixed; boundary="`+boundary+`"`)
	b.WriteString("\r\n--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	writeB64(&b, []byte(body))
	b.WriteString("--" + boundary + "\r\n")
	fmt.Fprintf(&b, "Content-Type: %s\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=%q\r\n\r\n", att.ContentType, att.Name)
	writeB64(&b, att.Data)
	b.WriteString("--" + boundary + "--\r\n")
	return b.Bytes(), nil
}

func writeB64(b *bytes.Buffer, data []byte) {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
}

func extractAddr(from string) string {
	if i := strings.LastIndex(from, "<"); i >= 0 {
		return strings.TrimSuffix(from[i+1:], ">")
	}
	return from
}
