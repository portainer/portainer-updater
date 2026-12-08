package agent

import (
	"context"
	"os"

	"github.com/portainer/portainer-updater/dockerstandalone"
	"github.com/portainer/portainer-updater/dockerswarm"
	"github.com/portainer/portainer-updater/logs"
	"github.com/portainer/portainer-updater/status"
	portainer "github.com/portainer/portainer/api"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

type EnvType string

const (
	EnvTypeDocker EnvType = "docker"
	// deprecated
	EnvTypeDockerStandalone EnvType = "standalone"
)

type AgentCommand struct {
	EnvType    EnvType `help:"The environment type. Supported types: 'docker' 'standalone'(deprecated)" default:"docker" enum:"docker,standalone"`
	ScheduleId string  `arg:"" help:"Schedule ID of the agent to upgrade to. e.g. 1" name:"schedule-id"`
	Image      string  `arg:"" help:"Image of the agent to upgrade to. e.g. portainer/agent:latest" name:"image" default:"portainer/agent:latest"`
}

func (r *AgentCommand) Run() error {
	ctx := context.Background()
	reporter := status.NewReporter(r.ScheduleId)

	var err error
	switch r.EnvType {
	case EnvTypeDocker, EnvTypeDockerStandalone:
		err = r.runDocker(ctx, reporter)
	default:
		err = errors.Errorf("unknown environment type: %s", r.EnvType)
	}

	if err != nil {
		reporter.Report(portainer.UpdaterPhaseFailed, err.Error())
	}

	return err
}

func (r *AgentCommand) runDocker(ctx context.Context, reporter *status.Reporter) error {
	dockerCli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return errors.Wrap(err, "unable to create docker client")
	}
	defer logs.CloseAndLogErr(dockerCli)

	if r.otherUpdaterRunning(ctx, dockerCli) {
		log.Info().Str("schedule-id", r.ScheduleId).Msg("Another updater is already running this update")
		reporter.Report(portainer.UpdaterPhaseAlreadyInProgress, "")

		return nil
	}

	reporter.Report(portainer.UpdaterPhaseStarted, "")

	heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
	defer stopHeartbeat()
	go reporter.Heartbeat(heartbeatCtx, status.HeartbeatInterval)

	dockerInfo, err := dockerCli.Info(ctx)
	if err != nil {
		return errors.Wrap(err, "unable to get docker info")
	}

	if dockerInfo.Swarm.NodeID != "" {
		err = r.runSwarm(ctx, dockerCli, reporter)
	} else {
		err = r.runStandalone(ctx, dockerCli, reporter)
	}
	if err != nil {
		return err
	}

	reporter.Report(portainer.UpdaterPhaseSucceeded, "")

	return nil
}

// otherUpdaterRunning reports whether another updater container is running this same update. A failure to check is
// logged and treated as no other updater, so the update still runs.
func (r *AgentCommand) otherUpdaterRunning(ctx context.Context, dockerCli client.APIClient) bool {
	selfID, err := os.Hostname()
	if err != nil {
		log.Warn().Err(err).Msg("Unable to read the updater container ID, skipping the check for another updater")

		return false
	}

	running, err := findOtherUpdater(ctx, dockerCli, selfID, os.Args[1:])
	if err != nil {
		log.Warn().Err(err).Msg("Unable to check for another updater")

		return false
	}

	return running
}

func (r *AgentCommand) runSwarm(ctx context.Context, dockerCli *client.Client, reporter *status.Reporter) error {
	log.Info().
		Str("image", r.Image).
		Str("schedule-id", r.ScheduleId).
		Str("env", "swarm").
		Msg("Updating Portainer agent")
	service, err := dockerswarm.FindAgentService(ctx, dockerCli)
	if err != nil {
		return errors.WithMessage(err, "failed finding service")
	}

	if spec := service.Spec.TaskTemplate.ContainerSpec; spec != nil && alreadyUpdated(spec.Labels, r.ScheduleId) {
		log.Info().Msg("Agent already updated")

		return nil
	}

	reporter.Report(portainer.UpdaterPhasePulling, "")

	return dockerswarm.Update(ctx, dockerCli, r.Image, service, func(config *swarm.ContainerSpec) {
		config.Env = dockerstandalone.UpdateEnv(config.Env, r.ScheduleId)
		config.Labels = dockerstandalone.UpdateLabels(config.Labels, r.ScheduleId)
	}, dockerswarm.UpdateOptions{
		ExtendedHealthCheck: false,
	})
}

func (r *AgentCommand) runStandalone(ctx context.Context, dockerCli *client.Client, reporter *status.Reporter) error {
	log.Info().
		Str("image", r.Image).
		Str("schedule-id", r.ScheduleId).
		Str("env", "standalone").
		Msg("Updating Portainer agent")
	oldContainer, err := dockerstandalone.FindAgentContainer(ctx, dockerCli)
	if err != nil {
		return errors.WithMessage(err, "failed finding container id")
	}

	if alreadyUpdated(oldContainer.Labels, r.ScheduleId) {
		log.Info().Msg("Agent already updated")

		return nil
	}

	reporter.Report(portainer.UpdaterPhasePulling, "")

	return dockerstandalone.Update(ctx, dockerCli, oldContainer.ID, r.Image, func(config *container.Config) {
		config.Env = dockerstandalone.UpdateEnv(config.Env, r.ScheduleId)
		config.Labels = dockerstandalone.UpdateLabels(config.Labels, r.ScheduleId)
	}, dockerstandalone.UpdateOptions{Agent: true})
}

// alreadyUpdated reports whether the agent carries the label of this update, meaning an earlier run finished it
func alreadyUpdated(labels map[string]string, scheduleID string) bool {
	return labels[dockerstandalone.UpdateScheduleIDLabel] == scheduleID
}
