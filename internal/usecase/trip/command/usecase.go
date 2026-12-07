package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/model"
)

type Usecase struct {
	trips    tripRepository
	history  historyRepository
	commands commandRepository
	tx       txManager
}

func New(
	trips tripRepository,
	history historyRepository,
	commands commandRepository,
	tx txManager,
) *Usecase {
	return &Usecase{trips: trips, history: history, commands: commands, tx: tx}
}

func (u *Usecase) Execute(ctx context.Context, input model.CreateTripCommandInput) (trip.Trip, error) {
	if input.CommandID == uuid.Nil {
		return trip.Trip{}, &trip.ValidationError{
			Field:   "command_id",
			Message: "must be a nonzero UUID",
		}
	}
	if err := trip.ValidateNewTrip(
		input.Trip.UserID,
		input.Trip.DriverID,
		input.Trip.StartPoint,
		input.Trip.EndPoint,
		input.Trip.Price,
	); err != nil {
		return trip.Trip{}, err
	}

	newTrip := trip.Trip{
		ID:         uuid.New(),
		UserID:     input.Trip.UserID,
		DriverID:   input.Trip.DriverID,
		StartPoint: input.Trip.StartPoint,
		EndPoint:   input.Trip.EndPoint,
		Price:      input.Trip.Price,
	}

	var created trip.Trip

	err := u.tx.Do(ctx, func(txCtx context.Context) error {
		claimed, err := u.commands.Claim(txCtx, input.CommandID, newTrip.ID)
		if err != nil {
			return fmt.Errorf("claim trip command: %w", err)
		}
		if !claimed {
			return trip.ErrCommandDuplicate
		}

		created, err = u.trips.Create(txCtx, newTrip)
		if err != nil {
			return fmt.Errorf("create trip from command: %w", err)
		}

		reason := "trip created from command"
		if err := u.history.Create(
			txCtx,
			created.ID,
			nil,
			created.Status,
			&reason,
		); err != nil {
			return fmt.Errorf("record initial trip status from command: %w", err)
		}

		return nil
	})
	if err != nil {
		return trip.Trip{}, err
	}

	return created, nil
}
