package admin

import (
	"errors"
	"net/http"
	netmail "net/mail"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/mail"
)

type mailPageData struct {
	shellData
	FileHash      string
	Configured    bool
	Host          string
	Port          string
	Security      string
	Username      string
	HasPassword   bool
	PasswordHint  string
	From          string
	OwnerTo       string
	TestTo        string
	TestResult    string
	TestOK        bool
	StaleConflict bool
	CurrentOnDisk string
}

func (h *Handler) handleMailGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh, _ := config.ConfigHash(h.svc.DataDir)
	d := configToMailForm(h.newShell(r, "Email", "connect/mail"), cfg, fh)
	if r.URL.Query().Get("saved") == "1" {
		d.Flash = "Email settings saved."
	}
	h.render(w, http.StatusOK, "mail.html", d)
}

func (h *Handler) handleMailPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh := r.FormValue("file_hash")
	next := *cfg

	if r.FormValue("action") == "disable" {
		next.Mail = nil
	} else {
		d := parseMailForm(r, h.newShell(r, "Email", "connect/mail"), cfg)
		port, err := strconv.Atoi(d.Port)
		if err != nil || port < 1 || port > 65535 {
			addFieldError(&d.shellData, "port", "Port", "must be a number between 1 and 65535")
		}
		m := &config.Mail{
			Host:     d.Host,
			Port:     port,
			Security: d.Security,
			Username: d.Username,
		}
		if fromAddr, err := netmail.ParseAddress(d.From); err == nil {
			m.From = *fromAddr
		} else {
			addFieldError(&d.shellData, "from", "From address", `must be a valid email address, like "Shop <bookings@example.com>"`)
		}
		if d.OwnerTo != "" {
			if ownerAddr, err := netmail.ParseAddress(d.OwnerTo); err == nil {
				m.OwnerTo = *ownerAddr
			} else {
				addFieldError(&d.shellData, "owner_to", "Owner notification address", "must be a valid email address")
			}
		} else {
			m.OwnerTo = m.From
		}
		if len(d.ErrorItems) > 0 {
			h.render(w, http.StatusBadRequest, "mail.html", d)
			return
		}

		// Write-only password: empty on save keeps what is already configured.
		// Validate and save config.toml BEFORE writing the secret file so a
		// refused save (400 or 409) leaves any existing secret byte-identical.
		pw := r.FormValue("password")
		if pw != "" {
			m.PasswordFile = "secrets/smtp_password"
			m.PasswordEnv = ""
		} else if m.Username != "" && cfg.Mail != nil {
			m.PasswordFile = cfg.Mail.PasswordFile
			m.PasswordEnv = cfg.Mail.PasswordEnv
		}
		next.Mail = m
	}

	if err := config.ValidateConfig(h.svc.DataDir, &next); err != nil {
		d := parseMailForm(r, h.newShell(r, "Email", "connect/mail"), cfg)
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusBadRequest, "mail.html", d)
		return
	}
	if fh != "" {
		if curHash, herr := config.ConfigHash(h.svc.DataDir); herr == nil && curHash != fh {
			fresh, _ := config.ConfigHash(h.svc.DataDir)
			d := parseMailForm(r, h.newShell(r, "Email", "connect/mail"), cfg)
			d.FileHash = fresh
			d.StaleConflict = true
			if cur, lerr := config.LoadConfig(h.svc.DataDir); lerr == nil && cur != nil {
				d.CurrentOnDisk = string(config.FormatConfig(cur))
			}
			d.Error = "These settings changed since you opened this page. Review the current settings below and save again to overwrite them."
			h.render(w, http.StatusConflict, "mail.html", d)
			return
		}
	}
	if r.FormValue("action") != "disable" {
		if pw := r.FormValue("password"); pw != "" {
			if _, werr := config.WriteSecret(h.svc.DataDir, "smtp_password", pw); werr != nil {
				d := parseMailForm(r, h.newShell(r, "Email", "connect/mail"), cfg)
				d.Error = "Could not save SMTP password."
				h.render(w, http.StatusInternalServerError, "mail.html", d)
				return
			}
		}
	}

	_, err = config.SaveConfig(h.svc.DataDir, &next, fh)
	if errors.Is(err, config.ErrStale) {
		fresh, _ := config.ConfigHash(h.svc.DataDir)
		d := parseMailForm(r, h.newShell(r, "Email", "connect/mail"), cfg)
		d.FileHash = fresh
		d.StaleConflict = true
		if cur, lerr := config.LoadConfig(h.svc.DataDir); lerr == nil && cur != nil {
			d.CurrentOnDisk = string(config.FormatConfig(cur))
		}
		d.Error = "These settings changed since you opened this page. Review the current settings below and save again to overwrite them."
		h.render(w, http.StatusConflict, "mail.html", d)
		return
	}
	if err != nil {
		d := parseMailForm(r, h.newShell(r, "Email", "connect/mail"), cfg)
		h.setConfigError(&d.shellData, err)
		h.render(w, http.StatusBadRequest, "mail.html", d)
		return
	}
	http.Redirect(w, r, "/admin/mail?saved=1", http.StatusSeeOther)
}

func (h *Handler) handleMailTestPost(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.svc.DataDir)
	if err != nil {
		h.renderAuthError(w, http.StatusInternalServerError, "Could not load config", err.Error())
		return
	}
	fh, _ := config.ConfigHash(h.svc.DataDir)
	d := configToMailForm(h.newShell(r, "Email", "connect/mail"), cfg, fh)
	if cfg.Mail == nil {
		d.Error = "Save your SMTP settings before sending a test message."
		h.render(w, http.StatusBadRequest, "mail.html", d)
		return
	}
	if h.svc != nil && h.svc.Store != nil {
		if paused, err := h.svc.Store.IsOutboundPaused(r.Context()); err == nil && paused {
			d.TestOK = false
			d.TestResult = "Outbound delivery is paused. Verify this instance should send live emails, then run penciled outbound resume."
			h.render(w, http.StatusOK, "mail.html", d)
			return
		}
	}

	to := cfg.Mail.OwnerTo
	rawTo := strings.TrimSpace(r.FormValue("test_to"))
	d.TestTo = rawTo
	if rawTo != "" {
		parsed, err := netmail.ParseAddress(rawTo)
		if err != nil {
			addFieldError(&d.shellData, "test_to", "Recipient address", "enter a valid email address")
			h.render(w, http.StatusBadRequest, "mail.html", d)
			return
		}
		to = *parsed
	}

	pw, err := cfg.Mail.Password(h.svc.DataDir)
	if err != nil {
		d.Error = "SMTP password could not be read: " + err.Error()
		h.render(w, http.StatusBadRequest, "mail.html", d)
		return
	}
	if err := mail.SendTest(r.Context(), cfg, pw, to, h.now()); err != nil {
		d.TestOK = false
		d.TestResult = "Test message failed: " + err.Error()
		h.render(w, http.StatusOK, "mail.html", d)
		return
	}
	d.TestOK = true
	d.TestResult = "Test message sent to " + to.Address + "."
	h.render(w, http.StatusOK, "mail.html", d)
}

func configToMailForm(sh shellData, cfg *config.Config, hash string) mailPageData {
	d := mailPageData{
		shellData: sh,
		FileHash:  hash,
		Port:      "587",
		Security:  "starttls",
	}
	if m := cfg.Mail; m != nil {
		d.Configured = true
		d.Host = m.Host
		d.Port = strconv.Itoa(m.Port)
		d.Security = m.Security
		d.Username = m.Username
		d.From = formatMailAddr(m.From)
		d.OwnerTo = formatMailAddr(m.OwnerTo)
		d.TestTo = m.OwnerTo.Address
		if m.PasswordFile != "" {
			d.HasPassword = true
			d.PasswordHint = "Stored in a file only this computer's penciled can read (" + m.PasswordFile + "). Leave blank to keep it."
		} else if m.PasswordEnv != "" {
			d.HasPassword = true
			d.PasswordHint = "Read from environment variable " + m.PasswordEnv + ". Enter a new password to store in secrets/smtp_password instead."
		}
	}
	return d
}

func parseMailForm(r *http.Request, sh shellData, cfg *config.Config) mailPageData {
	d := configToMailForm(sh, cfg, r.FormValue("file_hash"))
	d.Host = strings.TrimSpace(r.FormValue("host"))
	d.Port = strings.TrimSpace(r.FormValue("port"))
	d.Security = strings.TrimSpace(r.FormValue("security"))
	d.Username = strings.TrimSpace(r.FormValue("username"))
	d.From = strings.TrimSpace(r.FormValue("from"))
	d.OwnerTo = strings.TrimSpace(r.FormValue("owner_to"))
	return d
}

func formatMailAddr(a netmail.Address) string {
	if a.Address == "" {
		return ""
	}
	if a.Name == "" {
		return a.Address
	}
	return a.String()
}
