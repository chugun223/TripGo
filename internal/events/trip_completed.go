package events

import (
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
)

const TripCompletedType = "trip.completed"

type TripCompleted struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

func NewTripCompleted(value trip.Trip, occurredAt time.Time) (TripCompleted, error) {
	if value.ID == uuid.Nil {
		return TripCompleted{}, errors.New("trip id must not be empty")
	}
	if value.FinishedAt == nil {
		return TripCompleted{}, errors.New("completed trip must have finished_at")
	}

	return TripCompleted{
		EventID:    uuid.New(),
		EventType:  TripCompletedType,
		TripID:     value.ID,
		UserID:     value.UserID,
		DriverID:   value.DriverID,
		Price:      value.Price,
		StartedAt:  value.StartedAt.UTC(),
		FinishedAt: value.FinishedAt.UTC(),
		OccurredAt: occurredAt.UTC(),
	}, nil
}
