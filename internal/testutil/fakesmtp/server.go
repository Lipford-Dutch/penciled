// Package fakesmtp is a local SMTP server for tests and scripts/accept.sh.
// It supports plain TCP, STARTTLS, implicit TLS, AUTH PLAIN, recording
// messages in memory and as .eml files, and fault injection.
package fakesmtp

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Message is one SMTP message accepted by the fake server.
type Message struct {
	From string
	To   []string
	Raw  []byte
}

// Options configures a fake SMTP server.
type Options struct {
	Addr          string // listen address; default "127.0.0.1:0"
	Dir           string // when non-empty, write each message as NNNN.eml here
	Username      string
	Password      string
	TLSConfig     *tls.Config
	ImplicitTLS   bool // when true, TLS starts immediately on accept
	RefuseAuth    bool
	RefuseData    bool
	RefuseRcpt    string // an address refused at RCPT TO with 550
	RcptReply     string // what RefuseRcpt gets instead of the 550
	DropAfterRcpt bool   // close the connection right after refusing RefuseRcpt
	RefuseRset    bool   // answer RSET with an error and stay inside the transaction
	GreetingDelay time.Duration
	SlowRcpt      string        // AcceptDelay holds only for mail to this address
	AcceptDelay   time.Duration // take the whole message, then wait this long before saying so
}

// Server is a running fake SMTP server.
type Server struct {
	opts Options
	ln   net.Listener

	mu        sync.Mutex
	msgs      []Message
	dialCount int
	conns     map[net.Conn]struct{}
	closed    bool
	closing   chan struct{}
	wg        sync.WaitGroup
}

// Start binds and starts a fake SMTP server.
func Start(opts Options) (*Server, error) {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:0"
	}
	if opts.Dir != "" {
		if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return nil, err
	}
	s := &Server{
		opts:    opts,
		ln:      ln,
		conns:   map[net.Conn]struct{}{},
		closing: make(chan struct{}),
	}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// Addr returns the bound host:port string.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Port returns the bound TCP port.
func (s *Server) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

// DialCount returns the number of TCP connections accepted so far.
func (s *Server) DialCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dialCount
}

// Messages returns a copy of all messages received so far.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Message, len(s.msgs))
	copy(out, s.msgs)
	return out
}

// Close stops accepting connections, closes active ones, and waits for handlers to exit.
func (s *Server) Close() error {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.closing)
	}
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	err := s.ln.Close()
	s.wg.Wait()
	return err
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = c.Close()
			return
		}
		s.dialCount++
		s.conns[c] = struct{}{}
		s.mu.Unlock()

		s.wg.Add(1)
		go func(conn net.Conn) {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			s.serveConn(conn)
		}(c)
	}
}

func (s *Server) serveConn(conn net.Conn) {
	isTLS := false
	if s.opts.TLSConfig != nil && s.opts.ImplicitTLS {
		tc := tls.Server(conn, s.opts.TLSConfig)
		if err := tc.Handshake(); err != nil {
			return
		}
		conn = tc
		isTLS = true
	}
	if s.opts.GreetingDelay > 0 {
		time.Sleep(s.opts.GreetingDelay)
	}

	tp := textproto.NewConn(conn)
	if err := tp.PrintfLine("220 localhost fakesmtp ready"); err != nil {
		return
	}

	var from string
	var to []string
	inMail := false // between an accepted MAIL and the end of its transaction
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(cmd) {
		case "EHLO":
			_ = tp.PrintfLine("250-localhost")
			if s.opts.TLSConfig != nil && !s.opts.ImplicitTLS && !isTLS {
				_ = tp.PrintfLine("250-STARTTLS")
			}
			_ = tp.PrintfLine("250 AUTH PLAIN")
		case "HELO":
			_ = tp.PrintfLine("250 localhost")
		case "STARTTLS":
			if s.opts.TLSConfig == nil || isTLS {
				_ = tp.PrintfLine("454 TLS not available")
				continue
			}
			_ = tp.PrintfLine("220 Ready to start TLS")
			tc := tls.Server(conn, s.opts.TLSConfig)
			if err := tc.Handshake(); err != nil {
				return
			}
			conn = tc
			tp = textproto.NewConn(conn)
			isTLS = true
		case "AUTH":
			if !s.handleAuth(tp, arg) {
				continue
			}
		case "MAIL":
			// As a real server does (RFC 5321 4.1.1.2): no MAIL inside a transaction.
			if inMail {
				_ = tp.PrintfLine("503 5.5.1 Error: nested MAIL command")
				continue
			}
			from = extractAngleAddr(arg)
			to = nil
			inMail = true
			_ = tp.PrintfLine("250 2.1.0 OK")
		case "RCPT":
			if rcpt := extractAngleAddr(arg); s.opts.RefuseRcpt != "" && rcpt == s.opts.RefuseRcpt {
				_ = tp.PrintfLine("%s", cmp.Or(s.opts.RcptReply, "550 5.1.1 User unknown"))
				if s.opts.DropAfterRcpt {
					return
				}
				continue
			}
			to = append(to, extractAngleAddr(arg))
			_ = tp.PrintfLine("250 2.1.5 OK")
		case "DATA":
			if s.opts.RefuseData {
				_ = tp.PrintfLine("550 5.7.1 Message refused")
				continue
			}
			_ = tp.PrintfLine("354 End data with <CR><LF>.<CR><LF>")
			raw, err := readDotData(tp)
			if err != nil {
				return
			}
			if err := s.record(Message{From: from, To: append([]string(nil), to...), Raw: raw}); err != nil {
				_ = tp.PrintfLine("451 Local storage error")
				continue
			}
			delay := s.opts.AcceptDelay
			if s.opts.SlowRcpt != "" && !slices.Contains(to, s.opts.SlowRcpt) {
				delay = 0
			}
			from = ""
			to = nil
			inMail = false
			select {
			case <-time.After(delay):
			case <-s.closing:
				return
			}
			_ = tp.PrintfLine("250 2.0.0 OK")
		case "RSET":
			if s.opts.RefuseRset {
				_ = tp.PrintfLine("500 5.5.1 RSET not available")
				continue
			}
			from, to = "", nil
			inMail = false
			_ = tp.PrintfLine("250 OK")
		case "NOOP":
			_ = tp.PrintfLine("250 OK")
		case "QUIT":
			_ = tp.PrintfLine("221 2.0.0 Bye")
			return
		default:
			_ = tp.PrintfLine("502 Command not implemented")
		}
	}
}

func (s *Server) handleAuth(tp *textproto.Conn, arg string) bool {
	if s.opts.RefuseAuth {
		_ = tp.PrintfLine("535 5.7.8 Authentication failed")
		return false
	}
	parts := strings.Fields(arg)
	if len(parts) == 0 || !strings.EqualFold(parts[0], "PLAIN") {
		_ = tp.PrintfLine("504 Unrecognized authentication type")
		return false
	}
	var payload string
	if len(parts) >= 2 {
		payload = parts[1]
	} else {
		_ = tp.PrintfLine("334 ")
		var err error
		payload, err = tp.ReadLine()
		if err != nil {
			return false
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		_ = tp.PrintfLine("535 5.7.8 Invalid base64")
		return false
	}
	fields := bytes.Split(decoded, []byte{0})
	if len(fields) != 3 {
		_ = tp.PrintfLine("535 5.7.8 Invalid PLAIN payload")
		return false
	}
	user, pass := string(fields[1]), string(fields[2])
	if (s.opts.Username != "" && user != s.opts.Username) ||
		(s.opts.Password != "" && pass != s.opts.Password) {
		_ = tp.PrintfLine("535 5.7.8 Authentication failed")
		return false
	}
	_ = tp.PrintfLine("235 2.7.0 Authentication successful")
	return true
}

func (s *Server) record(m Message) error {
	s.mu.Lock()
	s.msgs = append(s.msgs, m)
	seq := len(s.msgs)
	s.mu.Unlock()
	if s.opts.Dir == "" {
		return nil
	}
	finalPath := filepath.Join(s.opts.Dir, fmt.Sprintf("%04d.eml", seq))
	tmpPath := finalPath + ".tmp"
	if err := os.WriteFile(tmpPath, m.Raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, finalPath)
}

func extractAngleAddr(arg string) string {
	if i := strings.IndexByte(arg, '<'); i >= 0 {
		if j := strings.IndexByte(arg[i+1:], '>'); j >= 0 {
			return arg[i+1 : i+1+j]
		}
	}
	return strings.TrimSpace(arg)
}

func readDotData(tp *textproto.Conn) ([]byte, error) {
	dr := tp.DotReader()
	var buf bytes.Buffer
	sc := bufio.NewScanner(dr)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		buf.Write(sc.Bytes())
		buf.WriteString("\r\n")
	}
	return buf.Bytes(), sc.Err()
}
