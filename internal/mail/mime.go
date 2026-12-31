package mail

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
)

// Message holds the fields needed to assemble a raw RFC 5322 MIME email.
type Message struct {
	ID        string // optional Message-ID, without its domain; random when empty
	From      mail.Address
	To        mail.Address
	ReplyTo   mail.Address // optional; when Address is non-empty, sets Reply-To
	Subject   string
	Date      time.Time
	BaseURL   string
	Text      string
	HTML      string
	Logo      []byte // optional inline CID logo for HTML emails
	LogoType  string // MIME content type of Logo (image/png, image/jpeg, image/webp)
	LogoCID   string // Content-ID (without angle brackets) matching cid: in HTML
	ICS       []byte // optional; when non-empty, attached as invite.ics
	ICSMethod string // "REQUEST" or "CANCEL"
}

// FormatAddress validates addr and returns an RFC 5322 / RFC 2047 encoded
// address header value. It rejects any address whose email contains CR, LF,
// NUL, or fails net/mail.ParseAddress, and strips CR/LF/NUL from display names.
func FormatAddress(addr mail.Address) (string, error) {
	if strings.ContainsAny(addr.Address, "\r\n\x00") {
		return "", fmt.Errorf("invalid email address: contains newline or control character")
	}
	parsed, err := mail.ParseAddress(addr.Address)
	if err != nil || parsed.Address != addr.Address {
		return "", fmt.Errorf("invalid email address %q", sanitizeLine(addr.Address))
	}
	clean := mail.Address{
		Name:    sanitizeLine(addr.Name),
		Address: parsed.Address,
	}
	return clean.String(), nil
}

// BuildMIME encodes m into a complete RFC 5322 message with CRLF line endings.
// When m.ICS is non-empty, it produces multipart/mixed containing
// multipart/alternative (text/plain, text/html) and the text/calendar part.
func BuildMIME(m Message) ([]byte, error) {
	fromHeader, err := FormatAddress(m.From)
	if err != nil {
		return nil, fmt.Errorf("from: %w", err)
	}
	toHeader, err := FormatAddress(m.To)
	if err != nil {
		return nil, fmt.Errorf("to: %w", err)
	}
	var replyToHeader string
	if m.ReplyTo.Address != "" {
		replyToHeader, err = FormatAddress(m.ReplyTo)
		if err != nil {
			return nil, fmt.Errorf("reply-to: %w", err)
		}
	}
	subj := mime.QEncoding.Encode("utf-8", sanitizeLine(m.Subject))
	date := m.Date.UTC().Format(time.RFC1123Z)
	id := m.ID
	if id == "" {
		if id, err = randomID(); err != nil {
			return nil, err
		}
	}
	msgID := fmt.Sprintf("<%s@%s>", id, baseURLHost(m.BaseURL))

	var altBuf bytes.Buffer
	altWriter := multipart.NewWriter(&altBuf)
	if err := writeQPPart(altWriter, "text/plain; charset=utf-8", []byte(m.Text)); err != nil {
		return nil, err
	}
	if m.HTML != "" {
		if len(m.Logo) > 0 && m.LogoType != "" && m.LogoCID != "" {
			if err := writeHTMLWithLogo(altWriter, m.HTML, m.Logo, m.LogoType, m.LogoCID); err != nil {
				return nil, err
			}
		} else if err := writeQPPart(altWriter, "text/html; charset=utf-8", []byte(m.HTML)); err != nil {
			return nil, err
		}
	}
	if err := altWriter.Close(); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	writeHeader := func(k, v string) {
		out.WriteString(k)
		out.WriteString(": ")
		out.WriteString(sanitizeLine(v))
		out.WriteString("\r\n")
	}

	writeHeader("From", fromHeader)
	writeHeader("To", toHeader)
	if replyToHeader != "" {
		writeHeader("Reply-To", replyToHeader)
	}
	writeHeader("Subject", subj)
	writeHeader("Date", date)
	writeHeader("Message-ID", msgID)
	writeHeader("Auto-Submitted", "auto-generated")
	writeHeader("MIME-Version", "1.0")

	if len(m.ICS) == 0 {
		writeHeader("Content-Type", fmt.Sprintf("multipart/alternative; boundary=%q", altWriter.Boundary()))
		out.WriteString("\r\n")
		out.Write(altBuf.Bytes())
		return out.Bytes(), nil
	}

	var mixBuf bytes.Buffer
	mixWriter := multipart.NewWriter(&mixBuf)

	altHdr := textproto.MIMEHeader{}
	altHdr.Set("Content-Type", fmt.Sprintf("multipart/alternative; boundary=%q", altWriter.Boundary()))
	altPart, err := mixWriter.CreatePart(altHdr)
	if err != nil {
		return nil, err
	}
	if _, err := altPart.Write(altBuf.Bytes()); err != nil {
		return nil, err
	}

	method := m.ICSMethod
	if method == "" {
		method = "REQUEST"
	}
	icsHdr := textproto.MIMEHeader{}
	icsHdr.Set("Content-Type", fmt.Sprintf("text/calendar; charset=utf-8; method=%s", sanitizeLine(method)))
	icsHdr.Set("Content-Disposition", `attachment; filename="invite.ics"`)
	icsHdr.Set("Content-Transfer-Encoding", "quoted-printable")
	icsPart, err := mixWriter.CreatePart(icsHdr)
	if err != nil {
		return nil, err
	}
	qpw := quotedprintable.NewWriter(icsPart)
	if _, err := qpw.Write(m.ICS); err != nil {
		return nil, err
	}
	if err := qpw.Close(); err != nil {
		return nil, err
	}
	if err := mixWriter.Close(); err != nil {
		return nil, err
	}

	writeHeader("Content-Type", fmt.Sprintf("multipart/mixed; boundary=%q", mixWriter.Boundary()))
	out.WriteString("\r\n")
	out.Write(mixBuf.Bytes())
	return out.Bytes(), nil
}

func writeQPPart(mw *multipart.Writer, contentType string, body []byte) error {
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Type", contentType)
	hdr.Set("Content-Transfer-Encoding", "quoted-printable")
	p, err := mw.CreatePart(hdr)
	if err != nil {
		return err
	}
	qpw := quotedprintable.NewWriter(p)
	if _, err := qpw.Write(body); err != nil {
		return err
	}
	return qpw.Close()
}

func writeHTMLWithLogo(altWriter *multipart.Writer, htmlBody string, logo []byte, logoType, logoCID string) error {
	var relBuf bytes.Buffer
	relWriter := multipart.NewWriter(&relBuf)
	if err := writeQPPart(relWriter, "text/html; charset=utf-8", []byte(htmlBody)); err != nil {
		return err
	}
	imgHdr := textproto.MIMEHeader{}
	imgHdr.Set("Content-Type", sanitizeLine(logoType))
	imgHdr.Set("Content-Transfer-Encoding", "base64")
	imgHdr.Set("Content-ID", "<"+sanitizeLine(logoCID)+">")
	imgHdr.Set("Content-Disposition", fmt.Sprintf(`inline; filename=%q`, logoFilename(logoType)))
	imgPart, err := relWriter.CreatePart(imgHdr)
	if err != nil {
		return err
	}
	if err := writeBase64Lines(imgPart, logo); err != nil {
		return err
	}
	if err := relWriter.Close(); err != nil {
		return err
	}
	relHdr := textproto.MIMEHeader{}
	relHdr.Set("Content-Type", fmt.Sprintf("multipart/related; boundary=%q", relWriter.Boundary()))
	part, err := altWriter.CreatePart(relHdr)
	if err != nil {
		return err
	}
	_, err = part.Write(relBuf.Bytes())
	return err
}

func logoFilename(ct string) string {
	switch ct {
	case "image/jpeg":
		return "logo.jpg"
	case "image/webp":
		return "logo.webp"
	default:
		return "logo.png"
	}
}

func writeBase64Lines(w interface{ Write([]byte) (int, error) }, data []byte) error {
	enc := base64.StdEncoding.EncodeToString(data)
	for i := 0; i < len(enc); i += 76 {
		end := min(i+76, len(enc))
		if _, err := w.Write([]byte(enc[i:end] + "\r\n")); err != nil {
			return err
		}
	}
	return nil
}

func randomID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
