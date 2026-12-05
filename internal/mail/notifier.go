package mail

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// Notifier implements booking.Notifier and sends confirmation, reschedule,
// and cancellation emails to both the visitor and the owner.
type Notifier struct {
	DataDir        string
	Store          *store.Store
	Clock          func() time.Time // nil means time.Now
	ConnectTimeout time.Duration    // optional override for tests
	TotalTimeout   time.Duration    // optional override for tests
	RootCAs        *x509.CertPool   // optional extra CA pool for tests
}

// NewNotifier returns a Notifier for dataDir and st.
func NewNotifier(dataDir string, st *store.Store) *Notifier {
	return &Notifier{DataDir: dataDir, Store: st}
}

func (n *Notifier) now() time.Time {
	if n.Clock != nil {
		return n.Clock().UTC()
	}
	return time.Now().UTC()
}

// Booked sends confirmation emails to the visitor and the owner.
func (n *Notifier) Booked(ctx context.Context, b booking.Booking) error {
	return n.sendEvent(ctx, KindConfirmation, b, nil)
}

// Rescheduled sends reschedule emails to the visitor and the owner.
func (n *Notifier) Rescheduled(ctx context.Context, old, updated booking.Booking) error {
	return n.sendEvent(ctx, KindReschedule, updated, &old)
}

// Cancelled sends cancellation emails to the visitor and the owner.
func (n *Notifier) Cancelled(ctx context.Context, b booking.Booking) error {
	return n.sendEvent(ctx, KindCancellation, b, nil)
}

func (n *Notifier) sendEvent(ctx context.Context, kind Kind, b booking.Booking, old *booking.Booking) error {
	cfg, et, err := config.LoadType(n.DataDir, b.EventType)
	if err != nil {
		// Fall back to config.Load if the event type file was removed.
		cfg, _, err = config.Load(n.DataDir)
		if err != nil {
			return err
		}
	}
	if cfg.Mail == nil {
		return nil
	}

	at := b.UpdatedAt
	if at.IsZero() {
		at = n.now()
	}

	eventName := b.EventType
	if et != nil {
		eventName = et.Name
	}

	password, err := cfg.Mail.Password(n.DataDir)
	if err != nil {
		n.recordBothFailed(ctx, b.ID, kind, err, at)
		return err
	}

	seq, err := n.Store.NextICSSequence(ctx, b.ID)
	if err != nil {
		n.recordBothFailed(ctx, b.ID, kind, err, at)
		return err
	}

	sender := &Sender{
		Config:         cfg.Mail,
		Password:       password,
		ConnectTimeout: n.ConnectTimeout,
		TotalTimeout:   n.TotalTimeout,
		RootCAs:        n.RootCAs,
	}

	// Open one SMTP session for both messages. If dial, TLS, or auth fails,
	// fail fast and record both recipients as failed without a second dial.
	sess, err := sender.Open(ctx)
	if err != nil {
		n.recordBothFailed(ctx, b.ID, kind, err, at)
		return err
	}
	defer func() { _ = sess.Close() }()

	var errs []error
	roles := []struct {
		role Role
		to   mail.Address
	}{
		{RoleVisitor, mail.Address{Name: b.Name, Address: b.Email}},
		{RoleOwner, cfg.Mail.OwnerTo},
	}

	for _, r := range roles {
		// A session the last message broke (the server dropped the connection
		// or would not reset) is replaced, so one refused address does not
		// cost the other recipient their mail.
		if sess.Broken() {
			_ = sess.Close()
			fresh, oerr := sender.Open(ctx)
			if oerr != nil {
				errs = append(errs, fmt.Errorf("%s: %w", r.role, oerr))
				_ = n.Store.RecordMail(ctx, store.MailLog{BookingID: b.ID, Kind: string(kind), RecipientRole: string(r.role),
					Status: store.MailStatusFailed, Error: oerr.Error(), At: at})
				continue
			}
			sess = fresh
		}
		sendErr := n.sendOne(sess, cfg, eventName, kind, r.role, r.to, b, old, seq, at)
		status := store.MailStatusSent
		errText := ""
		if sendErr != nil {
			status = store.MailStatusFailed
			errText = sendErr.Error()
			errs = append(errs, fmt.Errorf("%s: %w", r.role, sendErr))
		}
		_ = n.Store.RecordMail(ctx, store.MailLog{
			BookingID:     b.ID,
			Kind:          string(kind),
			RecipientRole: string(r.role),
			Status:        status,
			Error:         errText,
			At:            at,
		})
	}
	return errors.Join(errs...)
}

func (n *Notifier) sendOne(
	sess *Session,
	cfg *config.Config,
	eventName string,
	kind Kind,
	role Role,
	to mail.Address,
	b booking.Booking,
	old *booking.Booking,
	seq int,
	at time.Time,
) error {
	rendered, err := Render(RenderInput{
		Kind:         kind,
		Role:         role,
		Booking:      b,
		OldBooking:   old,
		EventName:    eventName,
		BusinessName: cfg.Business.Name,
		BusinessZone: cfg.Business.TimeZone,
		TimeFormat:   cfg.Business.TimeFormat,
		BaseURL:      cfg.Server.BaseURL,
	})
	if err != nil {
		return err
	}

	icsBytes, err := BuildICS(ICSParams{
		Booking:      b,
		EventName:    eventName,
		BusinessName: cfg.Business.Name,
		BaseURL:      cfg.Server.BaseURL,
		Organizer:    cfg.Mail.From,
		Sequence:     seq,
		Cancel:       kind == KindCancellation,
		Now:          at,
		Description:  rendered.Text,
	})
	if err != nil {
		return err
	}

	method := "REQUEST"
	if kind == KindCancellation {
		method = "CANCEL"
	}

	raw, err := BuildMIME(Message{
		From:      cfg.Mail.From,
		To:        to,
		Subject:   rendered.Subject,
		Date:      at,
		BaseURL:   cfg.Server.BaseURL,
		Text:      rendered.Text,
		HTML:      rendered.HTML,
		ICS:       icsBytes,
		ICSMethod: method,
	})
	if err != nil {
		return err
	}
	return sess.Send(cfg.Mail.From.Address, to.Address, raw)
}

func (n *Notifier) recordBothFailed(ctx context.Context, bookingID int64, kind Kind, err error, at time.Time) {
	for _, role := range []string{store.MailRoleVisitor, store.MailRoleOwner} {
		_ = n.Store.RecordMail(ctx, store.MailLog{
			BookingID:     bookingID,
			Kind:          string(kind),
			RecipientRole: role,
			Status:        store.MailStatusFailed,
			Error:         err.Error(),
			At:            at,
		})
	}
}

// SendTest sends one plain+HTML test message to verify SMTP delivery end-to-end.
func SendTest(ctx context.Context, cfg *config.Config, password string, to mail.Address, now time.Time) error {
	if cfg.Mail == nil {
		return fmt.Errorf("mail is not configured")
	}
	text := fmt.Sprintf("This is a test message from penciled for %s.\n\nIf you received this, SMTP mail is working.\n", cfg.Business.Name)
	htmlBody := fmt.Sprintf("<!DOCTYPE html><html><body style=\"font-family:system-ui,sans-serif;\"><p>This is a test message from penciled for %s.</p><p>If you received this, SMTP mail is working.</p></body></html>", html.EscapeString(cfg.Business.Name))
	raw, err := BuildMIME(Message{
		From:    cfg.Mail.From,
		To:      to,
		Subject: "Test message from " + cfg.Business.Name,
		Date:    now.UTC(),
		BaseURL: cfg.Server.BaseURL,
		Text:    text,
		HTML:    htmlBody,
	})
	if err != nil {
		return err
	}
	sender := &Sender{Config: cfg.Mail, Password: password}
	return sender.Send(ctx, cfg.Mail.From.Address, to.Address, raw)
}
