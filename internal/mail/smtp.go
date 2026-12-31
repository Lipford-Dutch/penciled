package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

const (
	defaultConnectTimeout = 10 * time.Second
	defaultTotalTimeout   = 30 * time.Second
)

// Sender sends email over SMTP using standard library net/smtp and crypto/tls.
// Certificate verification is always enabled.
type Sender struct {
	Config         *config.Mail
	Password       string
	ConnectTimeout time.Duration  // default 10s
	TotalTimeout   time.Duration  // default 30s
	RootCAs        *x509.CertPool // optional extra CA pool (used in tests)
}

func (s *Sender) connectTimeout() time.Duration {
	if s.ConnectTimeout > 0 {
		return s.ConnectTimeout
	}
	return defaultConnectTimeout
}

func (s *Sender) totalTimeout() time.Duration {
	if s.TotalTimeout > 0 {
		return s.TotalTimeout
	}
	return defaultTotalTimeout
}

func (s *Sender) tlsConfig() *tls.Config {
	return &tls.Config{
		ServerName: s.Config.Host,
		MinVersion: tls.VersionTLS12,
		RootCAs:    s.RootCAs,
	}
}

// dialAndAuth connects to the SMTP server, negotiates TLS according to
// Config.Security, and authenticates with AUTH PLAIN.
func (s *Sender) dialAndAuth(ctx context.Context) (*smtp.Client, error) {
	if s.Config == nil {
		return nil, fmt.Errorf("mail is not configured")
	}
	if s.Config.Security == "none" && !config.IsLoopbackHost(s.Config.Host) {
		return nil, fmt.Errorf("security: \"none\" is only allowed for a loopback host")
	}

	deadline := time.Now().Add(s.totalTimeout())
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}

	addr := net.JoinHostPort(s.Config.Host, strconv.Itoa(s.Config.Port))
	dialer := &net.Dialer{Timeout: s.connectTimeout()}

	var conn net.Conn
	var err error
	if s.Config.Security == "tls" {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: s.tlsConfig()}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("tls connect %s: %w", addr, err)
		}
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("connect %s: %w", addr, err)
		}
	}

	if err := conn.SetDeadline(deadline); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, s.Config.Host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("connect %s: %w", addr, err)
	}

	if s.Config.Security == "starttls" {
		ok, _ := client.Extension("STARTTLS")
		if !ok {
			client.Close()
			return nil, fmt.Errorf("tls: server %s does not advertise STARTTLS", addr)
		}
		if err := client.StartTLS(s.tlsConfig()); err != nil {
			client.Close()
			return nil, fmt.Errorf("tls: %w", err)
		}
	}

	if s.Config.Username != "" {
		auth := smtp.PlainAuth("", s.Config.Username, s.Password, s.Config.Host)
		if err := client.Auth(auth); err != nil {
			client.Close()
			return nil, fmt.Errorf("auth: %w", scrubSecret(err, s.Password))
		}
	}
	return client, nil
}

// Session is an open SMTP connection that can transmit multiple messages
// without reconnecting.
type Session struct {
	client *smtp.Client
	// broken is set when a refused message could not be cleared with RSET
	// (the server refused it or dropped the connection): nothing more can be
	// sent on this session.
	broken bool
}

// Broken reports whether the session can no longer send.
func (sess *Session) Broken() bool { return sess == nil || sess.client == nil || sess.broken }

// Open connects, negotiates TLS, and authenticates (if Username is set).
func (s *Sender) Open(ctx context.Context) (*Session, error) {
	client, err := s.dialAndAuth(ctx)
	if err != nil {
		return nil, err
	}
	return &Session{client: client}, nil
}

// refusedError means that the mail server will not take mail for the address,
// now or later (a 5xx reply to RCPT). Another try would get the same answer.
type refusedError struct{ err error }

func (e *refusedError) Error() string { return "rcpt to: " + e.err.Error() }
func (e *refusedError) Unwrap() error { return e.err }

// onlyRefused reports whether every email that err is about was refused.
func onlyRefused(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, one := range joined.Unwrap() {
			if !onlyRefused(one) {
				return false
			}
		}
		return true
	}
	var refused *refusedError
	return errors.As(err, &refused)
}

// Send transmits one raw RFC 5322 message over the open session.
func (sess *Session) Send(from, to string, raw []byte) error {
	if strings.ContainsAny(from, "\r\n\x00") || strings.ContainsAny(to, "\r\n\x00") {
		return fmt.Errorf("invalid envelope address")
	}
	if err := sess.client.Mail(from); err != nil {
		sess.broken = sess.client.Reset() != nil
		return fmt.Errorf("mail from: %w", err)
	}
	// After MAIL FROM the server is inside a transaction. If the recipient
	// or DATA is refused, RSET ends it, so the next message on this session
	// (the owner's copy after a visitor address the server rejects) is not
	// turned away as a nested MAIL command.
	if err := sess.client.Rcpt(to); err != nil {
		sess.broken = sess.client.Reset() != nil
		if reply := (*textproto.Error)(nil); errors.As(err, &reply) && reply.Code >= 500 {
			return &refusedError{err}
		}
		return fmt.Errorf("rcpt to: %w", err)
	}
	wc, err := sess.client.Data()
	if err != nil {
		sess.broken = sess.client.Reset() != nil
		return fmt.Errorf("data: %w", err)
	}
	if _, err := wc.Write(raw); err != nil {
		_ = wc.Close()
		sess.broken = true
		return fmt.Errorf("write data: %w", err)
	}
	if err := wc.Close(); err != nil {
		// Refused at the end of DATA: the transaction is over; make sure the
		// connection is still there for the next message.
		sess.broken = sess.client.Noop() != nil
		return fmt.Errorf("finish data: %w", err)
	}
	return nil
}

// Close sends QUIT and closes the underlying connection.
func (sess *Session) Close() error {
	if sess == nil || sess.client == nil {
		return nil
	}
	err := sess.client.Quit()
	_ = sess.client.Close()
	sess.client = nil
	if err != nil {
		return fmt.Errorf("quit: %w", err)
	}
	return nil
}

// Check verifies the SMTP connection: connect, negotiate TLS, authenticate (when
// configured), and quit.
func (s *Sender) Check(ctx context.Context) error {
	sess, err := s.Open(ctx)
	if err != nil {
		return err
	}
	return sess.Close()
}

// Send transmits one raw RFC 5322 message from envelope sender from to recipient to.
func (s *Sender) Send(ctx context.Context, from, to string, raw []byte) error {
	sess, err := s.Open(ctx)
	if err != nil {
		return err
	}
	if err := sess.Send(from, to, raw); err != nil {
		_ = sess.client.Close()
		return err
	}
	return sess.Close()
}

// scrubSecret replaces any accidental occurrence of secret in err's text.
func scrubSecret(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, secret) {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(msg, secret, "[redacted]"))
}
