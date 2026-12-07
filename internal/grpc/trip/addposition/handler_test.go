package addposition_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chugun223/TripGo/internal/domain/trip"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/trip/addposition"
	"github.com/chugun223/TripGo/internal/model"
)

func TestAddPosition(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockpositionCreator(ctrl)
	id, at := uuid.New(), time.Now().UTC().Truncate(time.Microsecond)
	value := trip.Position{
		ID: 42, TripID: id,
		Coordinates: trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt:  at,
	}
	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, input model.CreatePositionInput) (trip.Position, error) {
			require.Equal(t, id, input.TripID)
			require.Equal(t, at, input.RecordedAt)
			return value, nil
		})

	response, err := addposition.New(usecase).Handle(context.Background(), &tripv1.AddPositionRequest{
		TripId:      id.String(),
		Coordinates: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt:  timestamppb.New(at),
	})
	require.NoError(t, err)
	require.Equal(t, value.ID, response.GetId())
	require.Equal(t, id.String(), response.GetTripId())
	require.Equal(t, at, response.GetRecordedAt().AsTime())
}

func TestAddPositionErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code codes.Code
	}{
		{"not found", trip.ErrTripNotFound, codes.NotFound},
		{"completed", trip.ErrTripCompleted, codes.FailedPrecondition},
		{"validation", &trip.ValidationError{Field: "coordinates.latitude", Message: "invalid"}, codes.InvalidArgument},
		{"internal", context.DeadlineExceeded, codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			usecase := NewMockpositionCreator(ctrl)
			usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip.Position{}, tc.err)

			response, err := addposition.New(usecase).Handle(context.Background(), &tripv1.AddPositionRequest{
				TripId:      uuid.NewString(),
				Coordinates: &tripv1.Coordinates{},
				RecordedAt:  timestamppb.Now(),
			})
			require.Nil(t, response)
			require.Equal(t, tc.code, status.Code(err))
		})
	}
}

func TestAddPositionRejectsMissingFields(t *testing.T) {
	for _, request := range []*tripv1.AddPositionRequest{
		{TripId: "bad", Coordinates: &tripv1.Coordinates{}, RecordedAt: timestamppb.Now()},
		{TripId: uuid.NewString(), RecordedAt: timestamppb.Now()},
		{TripId: uuid.NewString(), Coordinates: &tripv1.Coordinates{}},
	} {
		ctrl := gomock.NewController(t)
		response, err := addposition.New(NewMockpositionCreator(ctrl)).Handle(context.Background(), request)
		require.Nil(t, response)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
}
