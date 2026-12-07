package events

import (
	"context"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
)

type Finish struct {
	next      finishExecutor
	publisher tripCompletedPublisher
}

type finishExecutor interface {
	Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error)
}

type tripCompletedPublisher interface {
	PublishTripCompleted(ctx context.Context, value trip.Trip) error
}

func NewFinish(next finishExecutor, publisher tripCompletedPublisher) *Finish {
	return &Finish{next: next, publisher: publisher}
}

func (f *Finish) Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error) {
	result, err := f.next.Execute(ctx, id)
	if err != nil {
		return trip.Trip{}, err
	}

	_ = f.publisher.PublishTripCompleted(ctx, result)

	return result, nil
}
