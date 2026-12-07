package finish_test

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
	"github.com/chugun223/TripGo/internal/grpc/trip/finish"
)

func TestFinishTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMocktripFinisher(ctrl)
	id := uuid.New()
	finished := time.Now().UTC()
	value := trip.Trip{
		ID: id, UserID: uuid.New(), DriverID: uuid.New(), Status: trip.TripStatusCompleted,
		StartedAt: finished.Add(-time.Minute), FinishedAt: &finished,
	}
	usecase.EXPECT().Execute(gomock.Any(), id).Return(value, nil)

	response, err := finish.New(usecase).Handle(
		context.Background(),
		&tripv1.FinishTripRequest{TripId: id.String()},
	)
	require.NoError(t, err)
	require.Equal(t, tripv1.TripStatus_TRIP_STATUS_COMPLETED, response.GetStatus())
	require.NotNil(t, response.GetFinishedAt())
}

func TestFinishTripErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code codes.Code
	}{
		{"not found", trip.ErrTripNotFound, codes.NotFound},
		{"completed", trip.ErrTripCompleted, codes.FailedPrecondition},
		{"internal", context.DeadlineExceeded, codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			usecase := NewMocktripFinisher(ctrl)
			usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip.Trip{}, tc.err)

			response, err := finish.New(usecase).Handle(
				context.Background(),
				&tripv1.FinishTripRequest{TripId: uuid.NewString()},
			)
			require.Nil(t, response)
			require.Equal(t, tc.code, status.Code(err))
		})
	}
}

func TestFinishTripRejectsInvalidID(t *testing.T) {
	ctrl := gomock.NewController(t)
	response, err := finish.New(NewMocktripFinisher(ctrl)).Handle(
		context.Background(),
		&tripv1.FinishTripRequest{TripId: ""},
	)
	require.Nil(t, response)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
