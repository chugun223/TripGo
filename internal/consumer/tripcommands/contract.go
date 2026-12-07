package tripcommands

import (
	"context"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/model"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=tripcommands_test

type commandExecutor interface {
	Execute(ctx context.Context, input model.CreateTripCommandInput) (trip.Trip, error)
}

type dlqPublisher interface {
	PublishDLQ(ctx context.Context, message kafka.Message, reason string, cause error) error
}
