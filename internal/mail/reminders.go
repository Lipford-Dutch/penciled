package mail

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

// maxReminderAttempts is how often one reminder is tried before it is
// marked failed. A reminder is short-lived, so it gives up sooner than a
// confirmation.
const maxReminderAttempts = 3

// reminderStuckAfter is how long a reminder may stay claimed (sending)
// before it is taken to be from a worker that stopped mid-send.
const reminderStuckAfter = 10 * time.Minute

// ProcessReminders sends due reminder emails. While outbound delivery is
// paused it sends nothing and due reminders stay queued. When it runs, a
// reminder is sent only if its booking is still confirmed, still starts at
// the time the reminder was queued for and has not started yet; of several
// reminders due at once for one booking (after a pause, say) only the
// nearest is sent. It returns how many reminders it looked at.
func (n *Notifier) ProcessReminders(ctx context.Context, limit int) (int, error) {
	if paused, err := n.Store.IsOutboundPaused(ctx); err != nil {
		return 0, err
	} else if paused {
		return 0, nil
	}
	now := n.now()
	if err := n.Store.FailStuckReminders(ctx, now.Add(-reminderStuckAfter), now); err != nil {
		return 0, err
	}
	due, err := n.Store.DueReminders(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	// Due rows come oldest first, so the last one per booking is the nearest.
	nearest := map[int64]int64{}
	for _, r := range due {
		nearest[r.BookingID] = r.ID
	}
	var errs []error
	for _, r := range due {
		if ctx.Err() != nil {
			break
		}
		if nearest[r.BookingID] != r.ID {
			if err := n.Store.SkipReminder(ctx, r.ID, "a nearer reminder was due at the same time", now); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		// As for other mail: the end of ctx never cuts one being sent.
		if err := n.processReminder(context.WithoutCancel(ctx), r); err != nil {
			errs = append(errs, fmt.Errorf("reminder %d (booking %d): %w", r.ID, r.BookingID, err))
		}
	}
	return len(due), errors.Join(errs...)
}

func (n *Notifier) processReminder(ctx context.Context, r store.Reminder) error {
	// Pausing takes effect between reminders, not only between batches.
	if paused, err := n.Store.IsOutboundPaused(ctx); err != nil || paused {
		return err
	}
	now := n.now()
	claimed, err := n.Store.ClaimReminder(ctx, r.ID, now)
	if err != nil || !claimed {
		return err
	}
	finish := func(status, msg string) error {
		return n.Store.FinishReminder(ctx, r.ID, status, r.Attempts, now, msg, now)
	}
	b, err := n.Store.ByID(ctx, r.BookingID)
	switch {
	case errors.Is(err, store.ErrNoBooking):
		return finish(store.ReminderCancelled, "the appointment no longer exists")
	case err != nil:
		_ = n.Store.FinishReminder(ctx, r.ID, store.ReminderPending, r.Attempts, now.Add(time.Minute), err.Error(), now)
		return err
	case b.Status != booking.StatusConfirmed:
		return finish(store.ReminderCancelled, "the appointment was cancelled")
	case !b.Start.Equal(r.BookingStart):
		return finish(store.ReminderCancelled, "the appointment was moved")
	case !now.Before(b.Start):
		return finish(store.ReminderSkipped, "the appointment had already started")
	}

	sendErr := n.sendReminder(ctx, r.ID, b, now)
	now = n.now()
	if errors.Is(sendErr, errMailOff) {
		return finish(store.ReminderSkipped, "mail is off")
	}
	if sendErr == nil {
		return finish(store.ReminderSent, "")
	}
	attempts := r.Attempts + 1
	retryAt := now.Add(mailRetryDelay(attempts))
	if attempts >= maxReminderAttempts || !retryAt.Before(b.Start) {
		_ = n.Store.FinishReminder(ctx, r.ID, store.ReminderFailed, attempts, now, sendErr.Error(), now)
	} else {
		_ = n.Store.FinishReminder(ctx, r.ID, store.ReminderPending, attempts, retryAt, sendErr.Error(), now)
	}
	return sendErr
}

var errMailOff = errors.New("mail is off")

// sendReminder sends the visitor the reminder id about b.
func (n *Notifier) sendReminder(ctx context.Context, id int64, b booking.Booking, now time.Time) error {
	cfg, et, err := config.LoadType(n.DataDir, b.EventType)
	if err != nil {
		if cfg, err = config.LoadConfig(n.DataDir); err != nil {
			return err
		}
	}
	if cfg.Mail == nil {
		return errMailOff
	}
	eventName := et.DisplayName()
	password, err := cfg.Mail.Password(n.DataDir)
	if err != nil {
		return err
	}
	logoData, logoType, logoCID := n.loadLogo(cfg)
	rendered, err := Render(RenderInput{
		Kind:          KindReminder,
		Role:          RoleVisitor,
		Booking:       b,
		EventName:     eventName,
		BusinessName:  cfg.Business.Name,
		BusinessPhone: cfg.Business.Phone,
		BusinessEmail: cfg.Business.Email,
		BusinessZone:  cfg.Business.TimeZone,
		TimeFormat:    cfg.Business.TimeFormat,
		BaseURL:       cfg.Server.BaseURL,
		Locked:        booking.CutoffPassed(et, b.Start, now),
		Accent:        cfg.Brand.Accent,
		LogoCID:       logoCID,
		FooterText:    cfg.Brand.EmailFooter,
	})
	if err != nil {
		return err
	}
	to := mail.Address{Name: b.Name, Address: b.Email}
	raw, err := BuildMIME(Message{
		ID:       n.messageID(ctx, "reminder", id, to, rendered),
		From:     cfg.Mail.From,
		To:       to,
		ReplyTo:  customerReplyTo(cfg),
		Subject:  rendered.Subject,
		Date:     now,
		BaseURL:  cfg.Server.BaseURL,
		Text:     rendered.Text,
		HTML:     rendered.HTML,
		Logo:     logoData,
		LogoType: logoType,
		LogoCID:  logoCID,
	})
	if err != nil {
		return err
	}
	sender := &Sender{
		Config:         cfg.Mail,
		Password:       password,
		ConnectTimeout: n.ConnectTimeout,
		TotalTimeout:   n.TotalTimeout,
		RootCAs:        n.RootCAs,
	}
	return sender.Send(ctx, cfg.Mail.From.Address, to.Address, raw)
}
