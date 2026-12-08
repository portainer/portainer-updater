package agent

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
)

// updaterLabel marks the updater containers, set by the agent update edge stack
const updaterLabel = "io.portainer.updater=true"

// findOtherUpdater reports whether an older active updater container was started with the same arguments, which
// means it is running the same update. Only an older one counts, so of two updaters started together exactly one
// steps aside: the later one, or the one with the higher ID when they started at the same moment.
func findOtherUpdater(ctx context.Context, dockerCli client.APIClient, selfID string, args []string) (bool, error) {
	self, err := dockerCli.ContainerInspect(ctx, selfID)
	if err != nil {
		return false, fmt.Errorf("unable to inspect this updater container: %w", err)
	}

	containers, err := dockerCli.ContainerList(ctx, container.ListOptions{
		// A paused or restarting updater is still working on its update
		Filters: filters.NewArgs(
			filters.Arg("label", updaterLabel),
			filters.Arg("status", "running"),
			filters.Arg("status", "paused"),
			filters.Arg("status", "restarting"),
		),
	})
	if err != nil {
		return false, fmt.Errorf("unable to list the updater containers: %w", err)
	}

	for _, c := range containers {
		if c.ID == self.ID {
			continue
		}

		other, err := dockerCli.ContainerInspect(ctx, c.ID)
		if err != nil {
			return false, fmt.Errorf("unable to inspect updater container %s: %w", c.ID, err)
		}

		if slices.Equal(other.Args, args) && startedBefore(other.ContainerJSONBase, self.ContainerJSONBase) {
			return true, nil
		}
	}

	return false, nil
}

// startedBefore reports whether container a was created before container b, using the ID to break a tie
func startedBefore(a, b *container.ContainerJSONBase) bool {
	createdA, errA := time.Parse(time.RFC3339Nano, a.Created)
	createdB, errB := time.Parse(time.RFC3339Nano, b.Created)
	if errA == nil && errB == nil && !createdA.Equal(createdB) {
		return createdA.Before(createdB)
	}

	return a.ID < b.ID
}
