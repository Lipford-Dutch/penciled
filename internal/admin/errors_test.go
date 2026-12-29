package admin

import (
	"errors"
	"testing"
)

func TestConfigSaveFailureWithoutAField(t *testing.T) {
	h := Handler{logf: t.Logf}
	var sh shellData
	h.setConfigError(&sh, errors.New("disk full"))
	if sh.Error != "Could not save settings. Check the server log for details and try again." || len(sh.ErrorItems) != 0 {
		t.Fatalf("unexpected save error: %q, %v", sh.Error, sh.ErrorItems)
	}
}
