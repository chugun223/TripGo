package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/model"
	"github.com/chugun223/TripGo/internal/usecase/trip/command"
)

func validInput() model.CreateTripCommandInput {
	return model.CreateTripCommandInput{
		CommandID: uuid.New(),
		Trip: model.CreateTripInput{
			UserID:     uuid.New(),
			DriverID:   uuid.New(),
			StartPoint: trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
			EndPoint:   trip.Coordinates{Latitude: 59.8, Longitude: 30.4},
			Price:      1450,
		},
	}
}

func TestExecuteCreatesTripAndClaimsCommand(t *testing.T) {
	ctrl := gomock.NewController(t)
	trips := NewMocktripRepository(ctrl)
	history := NewMockhistoryRepository(ctrl)
	commands := NewMockcommandRepository(ctrl)
	tx := NewMocktxManager(ctrl)

	input := validInput()
	var claimedTripID uuid.UUID
	commands.EXPECT().Claim(gomock.Any(), input.CommandID, gomock.Any()).
		DoAndReturn(func(_ context.Context, _, tripID uuid.UUID) (bool, error) {
			claimedTripID = tripID
			return true, nil
		})
	trips.EXPECT().Create(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, value trip.Trip) (trip.Trip, error) {
			require.Equal(t, input.Trip.UserID, value.UserID)
			require.Equal(t, input.Trip.DriverID, value.DriverID)
			require.Equal(t, input.Trip.Price, value.Price)
			value.Status = trip.TripStatusActive
			return value, nil
		})
	history.EXPECT().Create(gomock.Any(), gomock.Any(), nil, trip.TripStatusActive, gomock.Any()).Return(nil)
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })

	usecase := command.New(trips, history, commands, tx)
	created, err := usecase.Execute(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, claimedTripID, created.ID)
	require.Equal(t, trip.TripStatusActive, created.Status)
}

func TestExecuteDuplicateCommandDoesNotCreateTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	trips := NewMocktripRepository(ctrl)
	history := NewMockhistoryRepository(ctrl)
	commands := NewMockcommandRepository(ctrl)
	tx := NewMocktxManager(ctrl)

	commands.EXPECT().Claim(gomock.Any(), gomock.Any(), gomock.Any()).Return(false, nil)
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })

	usecase := command.New(trips, history, commands, tx)
	_, err := usecase.Execute(context.Background(), validInput())
	require.ErrorIs(t, err, trip.ErrCommandDuplicate)
}

func TestExecuteRejectsMissingCommandID(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := command.New(
		NewMocktripRepository(ctrl),
		NewMockhistoryRepository(ctrl),
		NewMockcommandRepository(ctrl),
		NewMocktxManager(ctrl),
	)

	input := validInput()
	input.CommandID = uuid.Nil
	_, err := usecase.Execute(context.Background(), input)
	var validation *trip.ValidationError
	require.ErrorAs(t, err, &validation)
	require.Equal(t, "command_id", validation.Field)
}

func TestExecuteRejectsInvalidTripBeforeTransaction(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := command.New(
		NewMocktripRepository(ctrl),
		NewMockhistoryRepository(ctrl),
		NewMockcommandRepository(ctrl),
		NewMocktxManager(ctrl),
	)

	input := validInput()
	input.Trip.Price = -1
	_, err := usecase.Execute(context.Background(), input)
	var validation *trip.ValidationError
	require.ErrorAs(t, err, &validation)
	require.Equal(t, "price", validation.Field)
}

func TestExecuteReturnsClaimError(t *testing.T) {
	ctrl := gomock.NewController(t)
	commands := NewMockcommandRepository(ctrl)
	tx := NewMocktxManager(ctrl)

	claimErr := errors.New("database is down")
	commands.EXPECT().Claim(gomock.Any(), gomock.Any(), gomock.Any()).Return(false, claimErr)
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })

	usecase := command.New(
		NewMocktripRepository(ctrl),
		NewMockhistoryRepository(ctrl),
		commands,
		tx,
	)
	_, err := usecase.Execute(context.Background(), validInput())
	require.ErrorIs(t, err, claimErr)
}
