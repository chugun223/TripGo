package create_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/domain/trip"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/trip/create"
	"github.com/chugun223/TripGo/internal/model"
)

func sampleTrip() trip.Trip {
	return trip.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		StartPoint: trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   trip.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      1450,
		Status:     trip.TripStatusActive,
		StartedAt:  time.Now().UTC(),
	}
}

func TestCreateTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMocktripCreator(ctrl)
	value := sampleTrip()
	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, input model.CreateTripInput) (trip.Trip, error) {
			require.Equal(t, value.UserID, input.UserID)
			require.Equal(t, value.DriverID, input.DriverID)
			require.Equal(t, int64(1450), input.Price)
			return value, nil
		})

	response, err := create.New(usecase).Handle(context.Background(), &tripv1.CreateTripRequest{
		UserId:     value.UserID.String(),
		DriverId:   value.DriverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      1450,
	})
	require.NoError(t, err)
	require.Equal(t, value.ID.String(), response.GetId())
	require.Equal(t, value.UserID.String(), response.GetUserId())
	require.Equal(t, tripv1.TripStatus_TRIP_STATUS_ACTIVE, response.GetStatus())
	require.Nil(t, response.GetFinishedAt())
}

func TestCreateTripErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code codes.Code
	}{
		{"validation", &trip.ValidationError{Field: "price", Message: "must be non-negative"}, codes.InvalidArgument},
		{"driver busy", trip.ErrDriverBusy, codes.AlreadyExists},
		{"internal", context.DeadlineExceeded, codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			usecase := NewMocktripCreator(ctrl)
			usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip.Trip{}, tc.err)

			response, err := create.New(usecase).Handle(context.Background(), &tripv1.CreateTripRequest{
				UserId:     uuid.NewString(),
				DriverId:   uuid.NewString(),
				StartPoint: &tripv1.Coordinates{},
				EndPoint:   &tripv1.Coordinates{},
			})
			require.Nil(t, response)
			require.Equal(t, tc.code, status.Code(err))
		})
	}
}

func TestCreateTripRejectsMissingCoordinates(t *testing.T) {
	ctrl := gomock.NewController(t)
	response, err := create.New(NewMocktripCreator(ctrl)).Handle(
		context.Background(),
		&tripv1.CreateTripRequest{UserId: uuid.NewString(), DriverId: uuid.NewString()},
	)
	require.Nil(t, response)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
