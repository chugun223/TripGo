package command

import (
	"context"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=command_test

type tripRepository interface {
	Create(ctx context.Context, trip trip.Trip) (trip.Trip, error)
}

type historyRepository interface {
	Create(ctx context.Context, tripID uuid.UUID, fromStatus *trip.TripStatus, toStatus trip.TripStatus, reason *string) error
}

type commandRepository interface {
	Claim(ctx context.Context, commandID, tripID uuid.UUID) (bool, error)
}

type txManager interface {
	Do(ctx context.Context, fn func(context.Context) error) error
}
