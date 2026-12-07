package observability

import (
	"context"
	"log/slog"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
	"github.com/chugun223/TripGo/internal/model"
)

type CommandCreateExecutor interface {
	Execute(ctx context.Context, input model.CreateTripCommandInput) (trip.Trip, error)
}

type CreateCommand struct {
	next    CommandCreateExecutor
	metrics *telemetry.TripMetrics
	log     *slog.Logger
}

func NewCreateCommand(
	next CommandCreateExecutor,
	metrics *telemetry.TripMetrics,
	log *slog.Logger,
) *CreateCommand {
	return &CreateCommand{next: next, metrics: metrics, log: log}
}

func (o *CreateCommand) Execute(
	ctx context.Context,
	input model.CreateTripCommandInput,
) (trip.Trip, error) {
	result, err := o.next.Execute(ctx, input)
	if err != nil {
		return trip.Trip{}, err
	}

	o.metrics.Created.Add(ctx, 1)
	logger.WithTrace(ctx, o.log).InfoContext(
		ctx,
		"trip created from command",
		slog.String("command_id", input.CommandID.String()),
		slog.String("trip_id", result.ID.String()),
	)

	return result, nil
}
