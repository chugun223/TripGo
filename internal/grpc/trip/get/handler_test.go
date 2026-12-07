package get_test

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
	"github.com/chugun223/TripGo/internal/grpc/trip/get"
)

func TestGetTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMocktripGetter(ctrl)
	id := uuid.New()
	finished := time.Now().UTC()
	value := trip.Trip{
		ID: id, UserID: uuid.New(), DriverID: uuid.New(), Price: 100, Status: trip.TripStatusCompleted,
		StartedAt: finished.Add(-time.Minute), FinishedAt: &finished, LastPositionAt: &finished,
	}
	usecase.EXPECT().Execute(gomock.Any(), id).Return(value, nil)

	response, err := get.New(usecase).Handle(context.Background(), &tripv1.GetTripRequest{TripId: id.String()})
	require.NoError(t, err)
	require.Equal(t, id.String(), response.GetId())
	require.Equal(t, tripv1.TripStatus_TRIP_STATUS_COMPLETED, response.GetStatus())
	require.NotNil(t, response.GetFinishedAt())
	require.NotNil(t, response.GetLastPositionAt())
}

func TestGetTripErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code codes.Code
	}{
		{"not found", trip.ErrTripNotFound, codes.NotFound},
		{"internal", context.DeadlineExceeded, codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			usecase := NewMocktripGetter(ctrl)
			usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip.Trip{}, tc.err)

			response, err := get.New(usecase).Handle(
				context.Background(),
				&tripv1.GetTripRequest{TripId: uuid.NewString()},
			)
			require.Nil(t, response)
			require.Equal(t, tc.code, status.Code(err))
		})
	}
}

func TestGetTripRejectsInvalidID(t *testing.T) {
	ctrl := gomock.NewController(t)
	response, err := get.New(NewMocktripGetter(ctrl)).Handle(
		context.Background(),
		&tripv1.GetTripRequest{TripId: "not-a-uuid"},
	)
	require.Nil(t, response)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
