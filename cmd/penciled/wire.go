package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/api"
	"github.com/Lipford-Dutch/penciled/internal/booking"
	"github.com/Lipford-Dutch/penciled/internal/calendar"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
	"github.com/Lipford-Dutch/penciled/internal/mcp"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"github.com/Lipford-Dutch/penciled/internal/web"
)

// openService builds the booking service for a data folder: the config and
// event-type files, the database, busy sources and notifiers. Every command
// that touches bookings goes through it. Calendar busy time, calendar
// write-back and mail each register here with one line.
func openService(ctx context.Context, dataDir string, stderr io.Writer) (*booking.Service, func(), error) {
	dir := config.DataDir(dataDir)
	st, err := store.Open(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	if _, _, err := reconcileOutbound(ctx, dir, st, time.Now().UTC()); err != nil {
		st.Close()
		return nil, nil, err
	}
	svc := &booking.Service{
		DataDir: dir,
		Store:   st,
		Logf:    func(format string, args ...any) { fmt.Fprintf(stderr, format+"\n", args...) },
	}
	svc.Busy = append(svc.Busy, calendar.NewBusy(dir, st))                              // calendar busy time
	svc.Notifiers = append(svc.Notifiers, calendar.NewWriter(dir, st, googleEndpoints)) // calendar write-back
	svc.Notifiers = append(svc.Notifiers, mail.NewNotifier(dir, st))                    // mail
	return svc, func() { st.Close() }, nil
}

// newWebServer builds the public HTTP handler, mounts /admin and /api/v1 and registers any health checks.
func newWebServer(svc *booking.Service, opts web.Options, triggerSync func()) (*web.Server, *admin.Handler, error) {
	srv, err := web.New(svc, opts)
	if err != nil {
		return nil, nil, err
	}
	adm, err := admin.New(svc, admin.Options{
		Now:             opts.Now,
		Logf:            opts.Logf,
		Assets:          srv,
		GoogleEndpoints: googleEndpoints,
		TriggerSync:     triggerSync,
	})
	if err != nil {
		return nil, nil, err
	}
	srv.MountAdmin(adm)
	srv.MountAPI(api.New(svc, api.Options{Now: opts.Now, Logf: opts.Logf}))                   // /api/v1 & /api/skill.md, bearer tokens only
	srv.MountMCP(mcp.New(svc, mcp.Options{Now: opts.Now, Logf: opts.Logf, Version: version})) // /mcp, bearer tokens only
	registerCalendarChecks(srv, svc, opts.Now)                                                // calendar sources and write-back
	return srv, adm, nil
}
