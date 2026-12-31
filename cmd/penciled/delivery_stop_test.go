package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

// A server that stops while the mail server is slow finishes the mail it is on,
// starts no other, and sends nothing twice after the next start.
func TestStoppingNeverSendsAMailTwice(t *testing.T) {
	was := deliveryDrainTimeout
	deliveryDrainTimeout = 200 * time.Millisecond
	defer func() { deliveryDrainTimeout = was }()
	smtp, err := fakesmtp.Start(fakesmtp.Options{Username: "shop", Password: "test-pass", AcceptDelay: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer smtp.Close()
	svc, closeSvc, err := openService(context.Background(), fixtureWithMail(t, smtp.Port()), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSvc()
	svc.AsyncNotify = true
	now := time.Date(2027, 3, 9, 12, 0, 0, 0, time.UTC)
	start := func() (stop func()) {
		_, stop = startDeliveryWorker(svc, func() time.Time { return now }, t.Logf)
		time.Sleep(100 * time.Millisecond) // past its first look at the queue
		return stop
	}

	stop := start()
	for i, who := range []string{"ann@example.com", "bob@example.com"} {
		if _, err := svc.Book(context.Background(), booking.Request{
			Type: "intro-call", Start: now.AddDate(0, 0, 3).Add(time.Duration(2+i) * time.Hour), Name: "A Customer", Email: who,
		}, now); err != nil {
			t.Fatal(err)
		}
	}
	stop()
	if got := len(smtp.Messages()); got != 2 { // the first customer's, and the owner's copy
		t.Errorf("%d messages when stopped, want 2", got)
	}

	stop = start()
	stop()
	sent := map[string]int{}
	for _, m := range smtp.Messages() {
		sent[m.To[0]]++
	}
	if sent["ann@example.com"] != 1 || sent["bob@example.com"] != 1 || len(smtp.Messages()) != 4 {
		t.Errorf("sent %v, want one to each customer and two to the owner", sent)
	}
}
