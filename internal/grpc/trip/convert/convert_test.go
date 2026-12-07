package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chugun223/TripGo/internal/domain/trip"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/trip/convert"
)

func TestTripConversionDoesNotExposeZeroTimestamps(t *testing.T) {
	value := trip.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		Status: trip.TripStatusActive,
	}
	converted := convert.Trip(value)
	require.Equal(t, value.ID.String(), converted.GetId())
	require.Nil(t, converted.GetStartedAt())
	require.Nil(t, converted.GetFinishedAt())
	require.Nil(t, converted.GetLastPositionAt())

	finished := time.Now().UTC().Truncate(time.Microsecond)
	value.FinishedAt = &finished
	converted = convert.Trip(value)
	require.NotNil(t, converted.GetFinishedAt())
	require.Equal(t, finished, converted.GetFinishedAt().AsTime())
}

func TestPositionConversion(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Microsecond)
	value := trip.Position{
		ID: 7, TripID: uuid.New(),
		Coordinates: trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt:  at,
	}
	converted := convert.Position(value)
	require.Equal(t, int64(7), converted.GetId())
	require.Equal(t, value.TripID.String(), converted.GetTripId())
	require.Equal(t, 59.9, converted.GetCoordinates().GetLatitude())
	require.Equal(t, at, converted.GetRecordedAt().AsTime())
}

func TestCreateTripInput(t *testing.T) {
	userID, driverID := uuid.New(), uuid.New()
	input, err := convert.CreateTripInput(&tripv1.CreateTripRequest{
		UserId:     userID.String(),
		DriverId:   driverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      1450,
	})
	require.NoError(t, err)
	require.Equal(t, userID, input.UserID)
	require.Equal(t, driverID, input.DriverID)
	require.Equal(t, int64(1450), input.Price)
}

func TestCreateTripInputValidation(t *testing.T) {
	for _, request := range []*tripv1.CreateTripRequest{
		{UserId: "bad", DriverId: uuid.NewString(), StartPoint: &tripv1.Coordinates{}, EndPoint: &tripv1.Coordinates{}},
		{UserId: uuid.NewString(), DriverId: uuid.NewString()},
		{UserId: uuid.NewString(), DriverId: uuid.NewString(), StartPoint: &tripv1.Coordinates{}, EndPoint: &tripv1.Coordinates{}, Price: -1},
	} {
		_, err := convert.CreateTripInput(request)
		var validation *trip.ValidationError
		require.ErrorAs(t, err, &validation)
	}
}

func TestAddPositionInput(t *testing.T) {
	id, at := uuid.New(), time.Now().UTC().Truncate(time.Microsecond)
	input, err := convert.AddPositionInput(&tripv1.AddPositionRequest{
		TripId:      id.String(),
		Coordinates: &tripv1.Coordinates{Latitude: -90, Longitude: 180},
		RecordedAt:  timestamppb.New(at),
	})
	require.NoError(t, err)
	require.Equal(t, id, input.TripID)
	require.Equal(t, -90.0, input.Coordinates.Latitude)
	require.Equal(t, 180.0, input.Coordinates.Longitude)
	require.Equal(t, at, input.RecordedAt)
}

func TestAddPositionInputValidation(t *testing.T) {
	for _, request := range []*tripv1.AddPositionRequest{
		{TripId: "bad", Coordinates: &tripv1.Coordinates{}, RecordedAt: timestamppb.Now()},
		{TripId: uuid.NewString(), RecordedAt: timestamppb.Now()},
		{TripId: uuid.NewString(), Coordinates: &tripv1.Coordinates{}},
		{TripId: uuid.NewString(), Coordinates: &tripv1.Coordinates{}, RecordedAt: &timestamppb.Timestamp{}},
	} {
		_, err := convert.AddPositionInput(request)
		var validation *trip.ValidationError
		require.ErrorAs(t, err, &validation)
	}
}
