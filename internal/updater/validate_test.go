package updater

import (
	"context"
	"strings"
	"testing"
)

func TestValidateSurfacesEngineStderr(t *testing.T) {
	script := "#!/bin/sh\necho 'CRITICAL ERROR: boom' >&2\nexit 3\n"
	bin := writeExecutable(t, t.TempDir(), "broken", script)
	_, err := ValidateUCI(context.Background(), bin, "Stockfish")
	if err == nil {
		t.Fatal("expected validation failure")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("error = %q, want engine stderr ('boom') surfaced", err)
	}
}
