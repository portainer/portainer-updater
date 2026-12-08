package agent

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/stretchr/testify/require"
)

type fakeContainer struct {
	created string
	args    []string
}

type fakeUpdaterClient struct {
	client.APIClient
	containers map[string]fakeContainer
	listErr    error
}

func (f *fakeUpdaterClient) ContainerList(context.Context, container.ListOptions) ([]container.Summary, error) {
	summaries := []container.Summary{}
	for id := range f.containers {
		summaries = append(summaries, container.Summary{ID: id})
	}

	return summaries, f.listErr
}

func (f *fakeUpdaterClient) ContainerInspect(_ context.Context, id string) (container.InspectResponse, error) {
	c := f.containers[id]

	return container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{ID: id, Created: c.created, Args: c.args}}, nil
}

func TestFindOtherUpdater(t *testing.T) {
	t.Parallel()

	const (
		selfID  = "bbbb"
		created = "2026-12-03T10:00:00.5Z"
	)
	ownArgs := []string{"agent", "--env-type", "standalone", "3", "portainer/agent:2.46.0"}
	otherSchedule := []string{"agent", "--env-type", "standalone", "4", "portainer/agent:2.46.0"}

	tests := []struct {
		name     string
		others   map[string]fakeContainer
		listErr  error
		expected bool
		wantErr  bool
	}{
		{name: "only this updater is running"},
		{name: "an older updater runs the same update", others: map[string]fakeContainer{"cccc": {created: "2026-12-03T10:00:00.45Z", args: ownArgs}}, expected: true},
		{name: "a newer updater runs the same update", others: map[string]fakeContainer{"cccc": {created: "2026-12-03T10:00:00.50001Z", args: ownArgs}}},
		{name: "an updater started at the same moment with a lower ID wins", others: map[string]fakeContainer{"aaaa": {created: created, args: ownArgs}}, expected: true},
		{name: "an updater started at the same moment with a higher ID steps aside", others: map[string]fakeContainer{"cccc": {created: created, args: ownArgs}}},
		{name: "an older updater runs a different schedule", others: map[string]fakeContainer{"cccc": {created: "2026-12-03T09:00:00Z", args: otherSchedule}}},
		{name: "listing fails", listErr: errors.New("daemon unavailable"), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			containers := map[string]fakeContainer{selfID: {created: created, args: ownArgs}}
			maps.Copy(containers, tt.others)

			running, err := findOtherUpdater(t.Context(), &fakeUpdaterClient{containers: containers, listErr: tt.listErr}, selfID, ownArgs)
			if tt.wantErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.expected, running)
		})
	}
}
