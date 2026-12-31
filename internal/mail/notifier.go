package mail

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"slices"
	"strings"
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
	MeetLinkWait   time.Duration    // how long confirmation waits for a Google Meet link (default 60s)
	RootCAs        *x509.CertPool   // optional extra CA pool for tests
}

// NewNotifier returns a Notifier for dataDir and st.
func NewNotifier(dataDir string, st *store.Store) *Notifier {
	return &Notifier{DataDir: dataDir, Store: st}
}

var (
	_ booking.Notifier         = (*Notifier)(nil)
	_ booking.TxNotifier       = (*Notifier)(nil)
	_ booking.StatusTxNotifier = (*Notifier)(nil)
)

// errPaused means outbound delivery is paused: the job was not tried and
// stays pending, with no attempt counted.
var errPaused = errors.New("outbound delivery is paused")

const (
	maxMailAttempts     = 5
	defaultMeetLinkWait = 60 * time.Second
)

func (n *Notifier) meetLinkWait() time.Duration {
	if n.MeetLinkWait > 0 {
		return n.MeetLinkWait
	}
	return defaultMeetLinkWait
}

func mailRetryDelay(attempt int) time.Duration {
	switch attempt {
	case 1:
		return 5 * time.Second
	case 2:
		return 30 * time.Second
	case 3:
		return 2 * time.Minute
	default:
		return 10 * time.Minute
	}
}

// OnBookedTx enqueues a confirmation mail job, and the event type's
// reminders, inside the booking transaction.
func (n *Notifier) OnBookedTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	if err := n.enqueueTx(ctx, tx, KindConfirmation, b, nil, ""); err != nil {
		return err
	}
	return n.scheduleRemindersTx(ctx, tx, b)
}

// OnCancelledTx enqueues a cancellation mail job and stops every reminder
// not yet sent, inside the cancel transaction.
func (n *Notifier) OnCancelledTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	if _, err := tx.CancelReminders(ctx, b.ID, n.stamp(b)); err != nil {
		return err
	}
	return n.enqueueTx(ctx, tx, KindCancellation, b, nil, "")
}

// OnRescheduledTx enqueues a reschedule mail job inside the reschedule
// transaction, stops the reminders for the old time and queues them for the
// new one.
func (n *Notifier) OnRescheduledTx(ctx context.Context, tx *store.Tx, old, updated booking.Booking) error {
	if _, err := tx.CancelReminders(ctx, updated.ID, n.stamp(updated)); err != nil {
		return err
	}
	if err := n.enqueueTx(ctx, tx, KindReschedule, updated, &old, ""); err != nil {
		return err
	}
	return n.scheduleRemindersTx(ctx, tx, updated)
}

// OnStatusTx enqueues a visitor-only job-status email ("on_the_way" or
// "completed") inside the booking status transaction when mail is
// configured. It is held for booking.StatusHold so the owner can undo it.
func (n *Notifier) OnStatusTx(ctx context.Context, tx *store.Tx, kind string, b booking.Booking, note string) error {
	cfg, err := config.LoadConfig(n.DataDir)
	if err != nil || cfg.Mail == nil {
		return nil
	}
	at := n.stamp(b)
	_, err = tx.EnqueueMail(ctx, store.MailOutboxJob{
		BookingID:    b.ID,
		Kind:         kind,
		Note:         note,
		BookingStart: b.Start,
		CreatedAt:    at,
		NextTryAt:    at.Add(booking.StatusHold),
	})
	return err
}

// scheduleRemindersTx queues b's reminders when mail is on and its event
// type asks for any. Reminders already due are not queued.
func (n *Notifier) scheduleRemindersTx(ctx context.Context, tx *store.Tx, b booking.Booking) error {
	cfg, et, err := config.LoadType(n.DataDir, b.EventType)
	if err != nil || cfg.Mail == nil || len(et.Reminders) == 0 {
		return nil
	}
	return tx.ScheduleReminders(ctx, b.ID, b.Start, et.Reminders, n.stamp(b))
}

// stamp is the time a change to b happened.
func (n *Notifier) stamp(b booking.Booking) time.Time {
	if b.UpdatedAt.IsZero() {
		return n.now()
	}
	return b.UpdatedAt
}

func (n *Notifier) enqueueTx(ctx context.Context, tx *store.Tx, kind Kind, b booking.Booking, old *booking.Booking, note string) error {
	cfg, err := config.LoadConfig(n.DataDir)
	if err != nil || cfg.Mail == nil {
		return nil
	}
	at := b.UpdatedAt
	if at.IsZero() {
		at = n.now()
	}
	job := store.MailOutboxJob{
		BookingID: b.ID,
		Kind:      string(kind),
		Note:      note,
		CreatedAt: at,
		NextTryAt: at,
	}
	if old != nil {
		job.OldStart = old.Start
		job.OldEnd = old.End
	}
	_, err = tx.EnqueueMail(ctx, job)
	return err
}

// ProcessPending delivers due mail_outbox jobs, scheduling retries with backoff
// on failure and marking jobs failed after maxMailAttempts, or at once when the
// mail server refuses the address. Returns the number of jobs processed.
func (n *Notifier) ProcessPending(ctx context.Context, limit int) (int, error) {
	if paused, err := n.Store.IsOutboundPaused(ctx); err != nil {
		return 0, err
	} else if paused {
		return 0, nil
	}
	now := n.now()
	jobs, err := n.Store.DueMailOutbox(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		// The end of ctx starts no more jobs, but never cuts the one being
		// sent: the mail server may have it already, and would get it again.
		err := n.processJob(context.WithoutCancel(ctx), job)
		if errors.Is(err, errPaused) {
			break // paused mid-batch: the rest stay pending
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("mail job %d (booking %d): %w", job.ID, job.BookingID, err))
		}
	}
	return len(jobs), errors.Join(errs...)
}

func (n *Notifier) processJob(ctx context.Context, job store.MailOutboxJob) error {
	now := n.now()
	b, err := n.Store.ByID(ctx, job.BookingID)
	if err != nil {
		_ = n.Store.MarkMailOutboxFailed(ctx, job.ID, job.Attempts+1, err.Error(), now)
		return err
	}
	var sendErr error
	switch job.Kind {
	case string(KindOnTheWay), string(KindCompleted):
		if reason := staleStatus(job, b); reason != "" {
			return n.Store.MarkMailOutboxSkipped(ctx, job.ID, reason, now)
		}
		sendErr = n.sendStatusEvent(ctx, Kind(job.Kind), b, job)
	case string(KindMeetingLink):
		switch {
		case b.Status != booking.StatusConfirmed:
			return n.Store.MarkMailOutboxSkipped(ctx, job.ID, "the appointment was cancelled", now)
		case !config.ValidVideoURL(b.Meeting.URL):
			return n.Store.MarkMailOutboxSkipped(ctx, job.ID, "no meeting link", now)
		}
		sendErr = n.sendMeetingLink(ctx, b, job)
	default:
		if job.Kind == string(KindConfirmation) && b.Meeting.Method == config.MethodGoogleMeet && b.Meeting.URL == "" {
			if ev, ok, err := n.Store.CalendarEvent(ctx, b.ID, "google"); err == nil && ok && ev.State == store.EventPending {
				deadline := job.CreatedAt.Add(n.meetLinkWait())
				if now.Before(deadline) {
					next := now.Add(5 * time.Second)
					if next.After(deadline) {
						next = deadline
					}
					return n.Store.DeferMailOutbox(ctx, job.ID, next, now)
				}
			}
		}
		var old *booking.Booking
		if !job.OldStart.IsZero() {
			o := b
			o.Start = job.OldStart
			o.End = job.OldEnd
			old = &o
		}
		sendErr = n.sendEvent(ctx, Kind(job.Kind), b, old, job.Note == NoteDetails, &job)
	}
	if errors.Is(sendErr, errPaused) {
		return sendErr
	}
	now = n.now() // the pause before the next try starts after this one
	if job.VisitorSent && job.Kind == string(KindConfirmation) && b.Meeting.Method == config.MethodGoogleMeet && b.Meeting.URL == "" {
		_ = n.Store.EnqueueMeetingLinkIfNeeded(ctx, b.ID, now)
	}
	if sendErr == nil {
		return n.Store.MarkMailOutboxSent(ctx, job.ID, now)
	}
	attempts := job.Attempts + 1
	if attempts >= maxMailAttempts || onlyRefused(sendErr) {
		_ = n.Store.MarkMailOutboxFailed(ctx, job.ID, attempts, sendErr.Error(), now)
	} else {
		_ = n.Store.MarkMailOutboxRetry(ctx, job.ID, attempts, now.Add(mailRetryDelay(attempts)), sendErr.Error(), now)
	}
	return sendErr
}

func (n *Notifier) now() time.Time {
	if n.Clock != nil {
		return n.Clock().UTC()
	}
	return time.Now().UTC()
}

// Booked sends confirmation emails to the visitor and the owner.
func (n *Notifier) Booked(ctx context.Context, b booking.Booking) error {
	return n.deliverSync(ctx, KindConfirmation, b, nil, false)
}

// Rescheduled sends reschedule emails to the visitor and the owner.
func (n *Notifier) Rescheduled(ctx context.Context, old, updated booking.Booking) error {
	return n.deliverSync(ctx, KindReschedule, updated, &old, false)
}

// Cancelled sends cancellation emails to the visitor and the owner.
func (n *Notifier) Cancelled(ctx context.Context, b booking.Booking) error {
	return n.deliverSync(ctx, KindCancellation, b, nil, false)
}

// deliverSync is called when Service.AsyncNotify is false (CLI and direct
// unit tests). If a pending outbox job exists for this booking, it processes
// it so the outbox state stays in sync; otherwise it sends directly.
func (n *Notifier) deliverSync(ctx context.Context, kind Kind, b booking.Booking, old *booking.Booking, details bool) error {
	if n.Store != nil {
		if paused, err := n.Store.IsOutboundPaused(ctx); err != nil {
			return err
		} else if paused {
			return nil
		}
		at := b.UpdatedAt
		if at.IsZero() {
			at = n.now()
		}
		if jobs, err := n.Store.DueMailOutbox(ctx, at.Add(time.Second), 50); err == nil {
			for _, j := range jobs {
				if j.BookingID == b.ID && j.Kind == string(kind) && (j.Note == NoteDetails) == details {
					return ignorePaused(n.processJob(ctx, j))
				}
			}
		}
	}
	return ignorePaused(n.sendEvent(ctx, kind, b, old, details, nil))
}

// ignorePaused treats a paused send as no error: the job stays queued.
func ignorePaused(err error) error {
	if errors.Is(err, errPaused) {
		return nil
	}
	return err
}

// staleStatus says why a job-status mail no longer applies to b, or "" when
// it does: the booking must still be confirmed, start when it did when the
// mail was queued, and carry the status (an undo clears it).
func staleStatus(job store.MailOutboxJob, b booking.Booking) string {
	switch {
	case b.Status != booking.StatusConfirmed:
		return "the appointment was cancelled"
	case !job.BookingStart.IsZero() && !b.Start.Equal(job.BookingStart):
		return "the appointment was moved"
	case job.Kind == string(KindOnTheWay) && b.OnTheWaySent.IsZero(),
		job.Kind == string(KindCompleted) && b.CompletedAt.IsZero():
		return "the status was undone"
	}
	return ""
}

func (n *Notifier) sendStatusEvent(ctx context.Context, kind Kind, b booking.Booking, job store.MailOutboxJob) error {
	if n.Store != nil {
		if paused, err := n.Store.IsOutboundPaused(ctx); err != nil {
			return err
		} else if paused {
			return errPaused
		}
	}
	cfg, et, err := config.LoadType(n.DataDir, b.EventType)
	if err != nil {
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
	eventName := et.DisplayName()
	record := func(status, errText string) {
		if n.Store == nil {
			return
		}
		_ = n.Store.RecordMail(ctx, store.MailLog{
			BookingID:     b.ID,
			Kind:          string(kind),
			RecipientRole: store.MailRoleVisitor,
			Status:        status,
			Error:         errText,
			At:            at,
		})
	}
	password, err := cfg.Mail.Password(n.DataDir)
	if err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	logoData, logoType, logoCID := n.loadLogo(cfg)
	rendered, err := Render(RenderInput{
		Kind:          kind,
		Role:          RoleVisitor,
		Booking:       b,
		StatusNote:    job.Note,
		EventName:     eventName,
		BusinessName:  cfg.Business.Name,
		BusinessPhone: cfg.Business.Phone,
		BusinessEmail: cfg.Business.Email,
		BusinessZone:  cfg.Business.TimeZone,
		TimeFormat:    cfg.Business.TimeFormat,
		BaseURL:       cfg.Server.BaseURL,
		Accent:        cfg.Brand.Accent,
		LogoCID:       logoCID,
		FooterText:    cfg.Brand.EmailFooter,
	})
	if err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	to := mail.Address{Name: b.Name, Address: b.Email}
	raw, err := BuildMIME(Message{
		ID:       n.messageID(ctx, "mail", job.ID, to, rendered),
		From:     cfg.Mail.From,
		To:       to,
		ReplyTo:  customerReplyTo(cfg),
		Subject:  rendered.Subject,
		Date:     at,
		BaseURL:  cfg.Server.BaseURL,
		Text:     rendered.Text,
		HTML:     rendered.HTML,
		Logo:     logoData,
		LogoType: logoType,
		LogoCID:  logoCID,
	})
	if err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	sender := &Sender{
		Config:         cfg.Mail,
		Password:       password,
		ConnectTimeout: n.ConnectTimeout,
		TotalTimeout:   n.TotalTimeout,
		RootCAs:        n.RootCAs,
	}
	if err := sender.Send(ctx, cfg.Mail.From.Address, to.Address, raw); err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	record(store.MailStatusSent, "")
	return nil
}

// sendMeetingLink sends the follow-up "Your meeting link" email (with an
// updated .ics invite carrying the join URL) to the customer only.
func (n *Notifier) sendMeetingLink(ctx context.Context, b booking.Booking, job store.MailOutboxJob) error {
	if n.Store != nil {
		if paused, err := n.Store.IsOutboundPaused(ctx); err != nil {
			return err
		} else if paused {
			return errPaused
		}
	}
	cfg, et, err := config.LoadType(n.DataDir, b.EventType)
	if err != nil {
		cfg, _, err = config.Load(n.DataDir)
		if err != nil {
			return err
		}
	}
	if cfg.Mail == nil {
		return nil
	}
	at := n.now()
	eventName := et.DisplayName()
	record := func(status, errText string) {
		if n.Store == nil {
			return
		}
		_ = n.Store.RecordMail(ctx, store.MailLog{
			BookingID:     b.ID,
			Kind:          string(KindMeetingLink),
			RecipientRole: store.MailRoleVisitor,
			Status:        status,
			Error:         errText,
			At:            at,
		})
	}
	password, err := cfg.Mail.Password(n.DataDir)
	if err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	seq, err := n.Store.NextICSSequence(ctx, b.ID)
	if err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	sender := &Sender{
		Config:         cfg.Mail,
		Password:       password,
		ConnectTimeout: n.ConnectTimeout,
		TotalTimeout:   n.TotalTimeout,
		RootCAs:        n.RootCAs,
	}
	sess, err := sender.Open(ctx)
	if err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	defer func() { _ = sess.Close() }()
	to := mail.Address{Name: b.Name, Address: b.Email}
	if err := n.sendOne(ctx, sess, cfg, eventName, KindMeetingLink, RoleVisitor, to, b, nil, false, seq, at, &job); err != nil {
		record(store.MailStatusFailed, err.Error())
		return err
	}
	record(store.MailStatusSent, "")
	return nil
}

// sendEvent emails the visitor, and a copy to the owner. With a job, it leaves
// out whoever has had theirs from an earlier try, and notes who gets it now.
func (n *Notifier) sendEvent(ctx context.Context, kind Kind, b booking.Booking, old *booking.Booking, details bool, job *store.MailOutboxJob) error {
	if n.Store != nil {
		if paused, err := n.Store.IsOutboundPaused(ctx); err != nil {
			return err
		} else if paused {
			return errPaused
		}
	}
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

	eventName := et.DisplayName()

	password, err := cfg.Mail.Password(n.DataDir)
	if err != nil {
		n.recordFailed(ctx, b.ID, kind, job, err, at)
		return err
	}

	seq, err := n.Store.NextICSSequence(ctx, b.ID)
	if err != nil {
		n.recordFailed(ctx, b.ID, kind, job, err, at)
		return err
	}

	sender := &Sender{
		Config:         cfg.Mail,
		Password:       password,
		ConnectTimeout: n.ConnectTimeout,
		TotalTimeout:   n.TotalTimeout,
		RootCAs:        n.RootCAs,
	}

	// One limit for both messages, however often a session has to be opened.
	sendCtx, cancel := context.WithTimeout(ctx, sender.totalTimeout())
	defer cancel()

	// Open one SMTP session for both messages. If dial, TLS, or auth fails,
	// fail fast and record it without a second dial.
	sess, err := sender.Open(sendCtx)
	if err != nil {
		n.recordFailed(ctx, b.ID, kind, job, err, at)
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
	if job != nil && job.Attempts%2 == 1 {
		// The first one may have used up the time of the last try.
		slices.Reverse(roles)
	}

	for _, r := range roles {
		if job.Sent(string(r.role)) {
			continue
		}
		// A session the last message broke (the server dropped the connection
		// or would not reset) is replaced, so one refused address does not
		// cost the other recipient their mail.
		if sess.Broken() {
			_ = sess.Close()
			fresh, oerr := sender.Open(sendCtx)
			if oerr != nil {
				errs = append(errs, fmt.Errorf("%s: %w", r.role, oerr))
				_ = n.Store.RecordMail(ctx, store.MailLog{BookingID: b.ID, Kind: string(kind), RecipientRole: string(r.role),
					Status: store.MailStatusFailed, Error: oerr.Error(), At: at})
				continue
			}
			sess = fresh
		}
		sendErr := n.sendOne(ctx, sess, cfg, eventName, kind, r.role, r.to, b, old, details, seq, at, job)
		status := store.MailStatusSent
		errText := ""
		if sendErr != nil {
			status = store.MailStatusFailed
			errText = sendErr.Error()
			errs = append(errs, fmt.Errorf("%s: %w", r.role, sendErr))
		} else if job != nil {
			_ = n.Store.MarkMailRecipientSent(ctx, job.ID, string(r.role))
			job.VisitorSent = job.VisitorSent || r.role == RoleVisitor
			job.OwnerSent = job.OwnerSent || r.role == RoleOwner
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
	ctx context.Context,
	sess *Session,
	cfg *config.Config,
	eventName string,
	kind Kind,
	role Role,
	to mail.Address,
	b booking.Booking,
	old *booking.Booking,
	details bool,
	seq int,
	at time.Time,
	job *store.MailOutboxJob,
) error {
	var logoData []byte
	var logoType, logoCID string
	var replyTo mail.Address
	if role == RoleVisitor {
		logoData, logoType, logoCID = n.loadLogo(cfg)
		replyTo = customerReplyTo(cfg)
	}
	rendered, err := Render(RenderInput{
		Kind:          kind,
		Role:          role,
		Booking:       b,
		OldBooking:    old,
		Details:       details,
		EventName:     eventName,
		BusinessName:  cfg.Business.Name,
		BusinessPhone: cfg.Business.Phone,
		BusinessEmail: cfg.Business.Email,
		BusinessZone:  cfg.Business.TimeZone,
		TimeFormat:    cfg.Business.TimeFormat,
		BaseURL:       cfg.Server.BaseURL,
		Accent:        cfg.Brand.Accent,
		LogoCID:       logoCID,
		FooterText:    cfg.Brand.EmailFooter,
	})
	if err != nil {
		return err
	}

	icsDesc := rendered.Text
	if kind == KindCancellation {
		// Never put cancellation reasons into calendar events.
		icsDesc = ""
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
		Description:  icsDesc,
	})
	if err != nil {
		return err
	}

	method := "REQUEST"
	if kind == KindCancellation {
		method = "CANCEL"
	}

	id := ""
	if job != nil {
		id = n.messageID(ctx, "mail", job.ID, to, rendered)
	}
	raw, err := BuildMIME(Message{
		ID:        id,
		From:      cfg.Mail.From,
		To:        to,
		ReplyTo:   replyTo,
		Subject:   rendered.Subject,
		Date:      at,
		BaseURL:   cfg.Server.BaseURL,
		Text:      rendered.Text,
		HTML:      rendered.HTML,
		Logo:      logoData,
		LogoType:  logoType,
		LogoCID:   logoCID,
		ICS:       icsBytes,
		ICSMethod: method,
	})
	if err != nil {
		return err
	}
	return sess.Send(cfg.Mail.From.Address, to.Address, raw)
}

// messageID is the Message-ID of a queued email to one person: the same on every
// try, so that a mail service that has the email already can drop the second one
// (#154). If the words have changed since the last try, such as when a meeting
// link was added, it is another email and gets another ID. It cannot be guessed:
// a stranger who sent an email with the same ID first could make ours vanish.
// Empty, for a random one, when there is no key to make it with.
func (n *Notifier) messageID(ctx context.Context, queue string, id int64, to mail.Address, r Rendered) string {
	if n.Store == nil {
		return ""
	}
	st, err := n.Store.InstanceState(ctx)
	if err != nil || st.InstanceID == "" {
		return ""
	}
	h := hmac.New(sha256.New, []byte(st.InstanceID))
	fmt.Fprintf(h, "%s %d %q %q %q", queue, id, to.Address, r.Subject, r.Text)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

const inlineLogoCID = "penciled-logo"

// customerReplyTo returns the Reply-To address for customer emails:
// business.email first, falling back to mail.owner_to, then empty (no header).
func customerReplyTo(cfg *config.Config) mail.Address {
	if cfg == nil {
		return mail.Address{}
	}
	if addr := strings.TrimSpace(cfg.Business.Email); addr != "" {
		return mail.Address{Name: cfg.Business.Name, Address: addr}
	}
	if cfg.Mail != nil && strings.TrimSpace(cfg.Mail.OwnerTo.Address) != "" {
		return cfg.Mail.OwnerTo
	}
	return mail.Address{}
}

func (n *Notifier) loadLogo(cfg *config.Config) ([]byte, string, string) {
	if cfg == nil || cfg.Brand.Logo == "" {
		return nil, "", ""
	}
	data, ct, err := config.ReadLogo(n.DataDir, cfg.Brand)
	if err != nil {
		return nil, "", ""
	}
	return data, ct, inlineLogoCID
}

// recordFailed notes a try that failed before it reached anyone, for everyone
// who still waits for their email. Whoever has it keeps "sent".
func (n *Notifier) recordFailed(ctx context.Context, bookingID int64, kind Kind, job *store.MailOutboxJob, err error, at time.Time) {
	for _, role := range []string{store.MailRoleVisitor, store.MailRoleOwner} {
		if job.Sent(role) {
			continue
		}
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
