package get

import (
	"context"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=get_test

type tripGetter interface {
	Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error)
}
