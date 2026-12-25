package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSystemUpdateSchedulesIndependentRestart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	args := filepath.Join(dir, "args")
	t.Setenv("ARGS", args)
	systemctl := filepath.Join(dir, "systemctl")
	require.NoError(t, os.WriteFile(systemctl, []byte(`#!/bin/sh
[ "$1" = show ] || exit 1
printf 'active\ninactive\n'
`), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "systemd-run"), []byte(`#!/bin/sh
printf '%s\n' "$@" > "$ARGS"
if [ "$INTERRUPT" = yes ]; then kill -TERM $$; fi
`), 0755))

	for _, interrupt := range []string{"no", "yes"} {
		// Losing the command's acknowledgement while the timer is active
		// must not be interpreted as a rejected restart.
		t.Setenv("INTERRUPT", interrupt)
		require.NoError(t, scheduleSystemdRestart(systemctl))
		data, err := os.ReadFile(args)
		require.NoError(t, err)
		fields := strings.Split(strings.TrimSpace(string(data)), "\n")
		require.Contains(t, fields, "--unit=nachoai-update-restart")
		require.Contains(t, fields, "--on-active=1500ms")
		require.Contains(t, fields, "--timer-property=AccuracySec=100ms")
		require.NotContains(t, fields, "--wait")
		require.Equal(t, []string{systemctl, "restart", "nachoai.service"}, fields[len(fields)-3:])
	}
}

func TestSystemUpdateRequiresConfirmedRestartFailure(t *testing.T) {
	systemctl := filepath.Join(t.TempDir(), "systemctl")
	require.NoError(t, os.WriteFile(systemctl, []byte(`#!/bin/sh
case "$*" in
  *nachoai-update-restart.timer*) printf '%s\n' "$UNITS" ;;
  *nachoai.service*) printf 'ActiveState=%s\nJob=%s\nMainPID=%s\n' "$STATE" "$JOB" "${PID_OVERRIDE:-$PPID}" ;;
  *) exit 1 ;;
esac
`), 0755))
	for _, tc := range []struct {
		name, units, state, job, pid string
		rollback                     bool
	}{
		{"timer pending", "active inactive", "active", "", "", false},
		{"restart running", "inactive active", "active", "", "", false},
		{"restart queued", "inactive inactive", "active", "123", "", false},
		{"shutting down", "inactive inactive", "deactivating", "", "", false},
		{"new process", "inactive inactive", "active", "", "0", false},
		{"incomplete response", "inactive", "active", "", "", false},
		{"restart refused", "inactive failed", "active", "", "", true},
		{"units collected", "inactive inactive", "active", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("UNITS", tc.units)
			t.Setenv("STATE", tc.state)
			t.Setenv("JOB", tc.job)
			t.Setenv("PID_OVERRIDE", tc.pid)
			require.Equal(t, tc.rollback, restartFailureConfirmed(systemctl))
		})
	}
	require.False(t, restartFailureConfirmed(systemctl+".missing"))
}
