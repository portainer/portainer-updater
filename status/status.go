// Package status writes the progress of an agent update to a file in the updater container, where the agent
// reads it and relays it to Portainer.
package status

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	portainer "github.com/portainer/portainer/api"

	"github.com/rs/zerolog/log"
	"github.com/segmentio/encoding/json"
)

const (
	// Not under /portainer-updater, which is the updater binary in its image
	linuxPath   = "/updater-status/status.json"
	windowsPath = `C:\updater-status\status.json`

	// HeartbeatInterval is how often the report time is refreshed while the updater works, so an updater that
	// stops responding goes silent
	HeartbeatInterval = 30 * time.Second
)

// Status is the content of the status file
type Status struct {
	ScheduleID string                 `json:"scheduleId"`
	Phase      portainer.UpdaterPhase `json:"phase"`
	Error      string                 `json:"error,omitempty"`
	UpdatedAt  int64                  `json:"updatedAt"`
}

// Reporter writes the status of one update
type Reporter struct {
	path       string
	scheduleID string
	now        func() time.Time

	mu      sync.Mutex
	current Status
}

// NewReporter returns a reporter for the update of a schedule, writing to the platform's status file
func NewReporter(scheduleID string) *Reporter {
	return newReporter(defaultPath(runtime.GOOS), scheduleID, time.Now)
}

func newReporter(path, scheduleID string, now func() time.Time) *Reporter {
	return &Reporter{path: path, scheduleID: scheduleID, now: now}
}

func defaultPath(goos string) string {
	if goos == "windows" {
		return windowsPath
	}

	return linuxPath
}

// Report records a phase, with the reason when the update failed. A write failure is logged but doesn't stop the
// update: the server falls back to its timer.
func (r *Reporter) Report(phase portainer.UpdaterPhase, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.current = Status{ScheduleID: r.scheduleID, Phase: phase, Error: reason}
	r.writeLocked()
}

// Heartbeat refreshes the report time until ctx is done
func (r *Reporter) Heartbeat(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.mu.Lock()
			if r.current.Phase != "" {
				r.writeLocked()
			}
			r.mu.Unlock()
		}
	}
}

// writeLocked writes the current status with a fresh time. The caller must hold r.mu.
func (r *Reporter) writeLocked() {
	r.current.UpdatedAt = r.now().Unix()

	if err := writeAtomic(r.path, r.current); err != nil {
		log.Warn().Err(err).Str("phase", string(r.current.Phase)).Msg("Unable to write the update status")
	}
}

// writeAtomic writes the status to a temporary file and renames it into place, so a reader never sees a partial file
func writeAtomic(path string, status Status) error {
	data, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("unable to encode the status: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("unable to create the status directory: %w", err)
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("unable to write the status: %w", err)
	}

	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("unable to replace the status: %w", err)
	}

	return nil
}
