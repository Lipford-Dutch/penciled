package mail_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func makeTestCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func TestSMTPSTARTTLSAndImplicitTLS(t *testing.T) {
	cert, pool := makeTestCert(t)
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{cert}}

	for _, mode := range []struct {
		name        string
		security    string
		implicitTLS bool
	}{
		{"starttls", "starttls", false},
		{"tls", "tls", true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			srv, err := fakesmtp.Start(fakesmtp.Options{
				Username:    "shop",
				Password:    "good-pass",
				TLSConfig:   tlsCfg,
				ImplicitTLS: mode.implicitTLS,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer srv.Close()

			cfg := &config.Mail{
				Host:     "127.0.0.1",
				Port:     srv.Port(),
				Security: mode.security,
				Username: "shop",
				From:     netmail.Address{Address: "shop@example.com"},
				OwnerTo:  netmail.Address{Address: "owner@example.com"},
			}
			sender := &mail.Sender{Config: cfg, Password: "good-pass", RootCAs: pool}
			if err := sender.Check(context.Background()); err != nil {
				t.Fatalf("Check(%s): %v", mode.security, err)
			}
			raw, err := mail.BuildMIME(mail.Message{
				From:    cfg.From,
				To:      cfg.OwnerTo,
				Subject: "TLS test",
				Date:    time.Now(),
				Text:    "hello over " + mode.security,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := sender.Send(context.Background(), cfg.From.Address, cfg.OwnerTo.Address, raw); err != nil {
				t.Fatalf("Send(%s): %v", mode.security, err)
			}
			if len(srv.Messages()) != 1 {
				t.Fatalf("got %d messages, want 1", len(srv.Messages()))
			}

			// Without the test CA, certificate verification must fail.
			untrusted := &mail.Sender{Config: cfg, Password: "good-pass"}
			if err := untrusted.Check(context.Background()); err == nil {
				t.Fatalf("expected untrusted cert error for %s", mode.security)
			}
		})
	}
}

func TestSMTPAuthFailureAndNoPasswordLeak(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{
		Username: "shop",
		Password: "real-password",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	badPass := "super-secret-wrong-pass"
	sender := &mail.Sender{
		Config: &config.Mail{
			Host:     "127.0.0.1",
			Port:     srv.Port(),
			Security: "none",
			Username: "shop",
		},
		Password: badPass,
	}
	err = sender.Check(context.Background())
	if err == nil {
		t.Fatal("expected auth failure, got nil")
	}
	if !strings.Contains(err.Error(), "auth:") {
		t.Errorf("error = %q, want it to report auth step", err.Error())
	}
	if strings.Contains(err.Error(), badPass) {
		t.Errorf("error leaked password: %q", err.Error())
	}
}

func TestSMTPTimeout(t *testing.T) {
	srv, err := fakesmtp.Start(fakesmtp.Options{
		GreetingDelay: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	sender := &mail.Sender{
		Config: &config.Mail{
			Host:     "127.0.0.1",
			Port:     srv.Port(),
			Security: "none",
			Username: "shop",
		},
		Password:       "p",
		ConnectTimeout: 100 * time.Millisecond,
		TotalTimeout:   100 * time.Millisecond,
	}
	err = sender.Check(context.Background())
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
}

func TestSMTPNoAuthWhenUsernameEmpty(t *testing.T) {
	// RefuseAuth: true proves the sender never issues AUTH when Username is empty.
	srv, err := fakesmtp.Start(fakesmtp.Options{RefuseAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	cfg := &config.Mail{
		Host:     "127.0.0.1",
		Port:     srv.Port(),
		Security: "none",
		From:     netmail.Address{Address: "shop@example.com"},
		OwnerTo:  netmail.Address{Address: "owner@example.com"},
	}
	sender := &mail.Sender{Config: cfg}
	if err := sender.Check(context.Background()); err != nil {
		t.Fatalf("Check without auth: %v", err)
	}
	raw, err := mail.BuildMIME(mail.Message{
		From:    cfg.From,
		To:      cfg.OwnerTo,
		Subject: "No-auth relay test",
		Date:    time.Now(),
		Text:    "hello without auth",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(context.Background(), cfg.From.Address, cfg.OwnerTo.Address, raw); err != nil {
		t.Fatalf("Send without auth: %v", err)
	}
	if len(srv.Messages()) != 1 {
		t.Fatalf("got %d messages, want 1", len(srv.Messages()))
	}
}
