package status

import (
	"context"
	"os"
	"testing"
	"testing/synctest"
	"time"

	portainer "github.com/portainer/portainer/api"
	"github.com/portainer/portainer/api/filesystem"

	"github.com/segmentio/encoding/json"
	"github.com/stretchr/testify/require"
)

func readStatus(t *testing.T, path string) Status {
	t.Helper()

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	var s Status
	require.NoError(t, json.Unmarshal(data, &s))

	return s
}

func TestReporter_Report(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		phase  portainer.UpdaterPhase
		reason string
	}{
		{name: "a progress phase", phase: portainer.UpdaterPhasePulling},
		{name: "a failure with its reason", phase: portainer.UpdaterPhaseFailed, reason: "unable to pull image"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := filesystem.JoinPaths(t.TempDir(), "missing-dir", "status.json")
			r := newReporter(path, "3", func() time.Time { return time.Unix(42, 0) })

			r.Report(tt.phase, tt.reason)

			require.Equal(t, Status{ScheduleID: "3", Phase: tt.phase, Error: tt.reason, UpdatedAt: 42}, readStatus(t, path))
			require.NoFileExists(t, path+".tmp")
		})
	}
}

func TestReporter_ReportReplacesTheEarlierPhase(t *testing.T) {
	t.Parallel()

	path := filesystem.JoinPaths(t.TempDir(), "status.json")
	r := newReporter(path, "3", time.Now)

	r.Report(portainer.UpdaterPhaseFailed, "boom")
	r.Report(portainer.UpdaterPhaseStarted, "")

	s := readStatus(t, path)
	require.Equal(t, portainer.UpdaterPhaseStarted, s.Phase)
	require.Empty(t, s.Error)
}

func TestReporter_Heartbeat(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		path := filesystem.JoinPaths(t.TempDir(), "status.json")
		r := newReporter(path, "3", time.Now)

		ctx, cancel := context.WithCancel(t.Context())
		go r.Heartbeat(ctx, HeartbeatInterval)

		time.Sleep(HeartbeatInterval / 2)
		synctest.Wait()
		require.NoFileExists(t, path, "nothing is written before the first phase")

		r.Report(portainer.UpdaterPhasePulling, "")
		first := readStatus(t, path).UpdatedAt

		time.Sleep(2 * HeartbeatInterval)
		synctest.Wait()

		refreshed := readStatus(t, path)
		require.Equal(t, portainer.UpdaterPhasePulling, refreshed.Phase)
		require.Greater(t, refreshed.UpdatedAt, first, "the heartbeat refreshes the report time")

		cancel()
		synctest.Wait()
	})
}

func TestDefaultPath(t *testing.T) {
	t.Parallel()

	require.Equal(t, linuxPath, defaultPath("linux"))
	require.Equal(t, windowsPath, defaultPath("windows"))
}
