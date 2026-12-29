package admin

import (
	"errors"
	"net/http"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

func (h *Handler) handleTypeArchivePost(w http.ResponseWriter, r *http.Request) {
	h.mutateType(w, r, "archive")
}

func (h *Handler) handleTypeRestorePost(w http.ResponseWriter, r *http.Request) {
	h.mutateType(w, r, "restore")
}

func (h *Handler) mutateType(w http.ResponseWriter, r *http.Request, action string) {
	slug := r.PathValue("slug")
	_, et, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Service not found", "No service with that link name exists.")
		return
	}
	if err != nil {
		if action == "toggle" {
			h.renderAuthError(w, http.StatusInternalServerError, "Could not load service", err.Error())
			return
		}
		h.logf("admin: load type %q for archive: %v", slug, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load service", "Please try again.")
		return
	}
	fh := r.FormValue("file_hash")
	var success string
	switch action {
	case "toggle":
		et.Enabled = !et.Enabled
		success = "saved=1"
	case "archive":
		et.Archived = true
		success = "flash=archived"
	case "restore":
		et.Archived = false
		success = "flash=restored"
	}
	if _, err := config.SaveEventType(h.svc.DataDir, et, fh); err != nil {
		if errors.Is(err, config.ErrStale) {
			http.Redirect(w, r, "/admin/event-types?err=stale", http.StatusSeeOther)
			return
		}
		if action != "toggle" {
			h.logf("admin: save archived=%t for %q: %v", et.Archived, slug, err)
		}
		http.Redirect(w, r, "/admin/event-types?err=save_failed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/event-types?"+success, http.StatusSeeOther)
}

func (h *Handler) handleTypeDeletePost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	_, _, err := config.LoadType(h.svc.DataDir, slug)
	if errors.Is(err, config.ErrNotFound) {
		h.renderAuthError(w, http.StatusNotFound, "Service not found", "No service with that link name exists.")
		return
	}
	if err != nil {
		h.logf("admin: load type %q for delete: %v", slug, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load service", "Please try again.")
		return
	}
	count, err := h.svc.Store.BookingCountForType(r.Context(), slug)
	if err != nil {
		h.logf("admin: count bookings for %q: %v", slug, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not check appointments", "Please try again.")
		return
	}
	if count > 0 {
		http.Redirect(w, r, "/admin/event-types/"+slug+"?err=has_bookings", http.StatusSeeOther)
		return
	}
	if err := config.DeleteEventType(h.svc.DataDir, slug); err != nil {
		if errors.Is(err, config.ErrNotFound) {
			h.renderAuthError(w, http.StatusNotFound, "Service not found", "No service with that link name exists.")
			return
		}
		h.logf("admin: delete type %q: %v", slug, err)
		h.renderAuthError(w, http.StatusInternalServerError, "Could not delete service", "Please try again.")
		return
	}
	http.Redirect(w, r, "/admin/event-types?flash=deleted", http.StatusSeeOther)
}
