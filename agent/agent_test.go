package agent

import (
	"testing"

	"github.com/portainer/portainer-updater/dockerstandalone"
	"github.com/stretchr/testify/require"
)

func TestAlreadyUpdated(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		labels   map[string]string
		expected bool
	}{
		{name: "the agent carries this update's label", labels: map[string]string{dockerstandalone.UpdateScheduleIDLabel: "7"}, expected: true},
		{name: "the agent carries another update's label", labels: map[string]string{dockerstandalone.UpdateScheduleIDLabel: "6"}},
		{name: "the agent has no labels", labels: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.expected, alreadyUpdated(tt.labels, "7"))
		})
	}
}
