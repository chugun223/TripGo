package watch

import (
	"context"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/hub/positions"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=watch_test

type tripGetter interface {
	Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error)
}

type positionHub interface {
	Subscribe(tripID uuid.UUID) (*positions.Subscription, bool)
}
