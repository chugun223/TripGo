package finish

import (
	"context"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=finish_test

type tripFinisher interface {
	Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error)
}
