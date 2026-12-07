package trip_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/chugun223/TripGo/internal/domain/trip"
)

func TestValidateNewTrip(t *testing.T) {
	valid := func() (uuid.UUID, uuid.UUID, trip.Coordinates, trip.Coordinates, int64) {
		return uuid.New(), uuid.New(),
			trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
			trip.Coordinates{Latitude: 59.8, Longitude: 30.4},
			1450
	}

	for _, tc := range []struct {
		name  string
		edit  func(*uuid.UUID, *uuid.UUID, *trip.Coordinates, *trip.Coordinates, *int64)
		field string
	}{
		{"zero user", func(userID, _ *uuid.UUID, _, _ *trip.Coordinates, _ *int64) { *userID = uuid.Nil }, "user_id"},
		{"zero driver", func(_, driverID *uuid.UUID, _, _ *trip.Coordinates, _ *int64) { *driverID = uuid.Nil }, "driver_id"},
		{"start latitude", func(_, _ *uuid.UUID, start, _ *trip.Coordinates, _ *int64) { start.Latitude = 91 }, "start_point.latitude"},
		{"start longitude", func(_, _ *uuid.UUID, start, _ *trip.Coordinates, _ *int64) { start.Longitude = -181 }, "start_point.longitude"},
		{"end latitude", func(_, _ *uuid.UUID, _, end *trip.Coordinates, _ *int64) { end.Latitude = -91 }, "end_point.latitude"},
		{"end longitude", func(_, _ *uuid.UUID, _, end *trip.Coordinates, _ *int64) { end.Longitude = 181 }, "end_point.longitude"},
		{"negative price", func(_, _ *uuid.UUID, _, _ *trip.Coordinates, price *int64) { *price = -1 }, "price"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			userID, driverID, start, end, price := valid()
			tc.edit(&userID, &driverID, &start, &end, &price)
			err := trip.ValidateNewTrip(userID, driverID, start, end, price)
			var validation *trip.ValidationError
			require.ErrorAs(t, err, &validation)
			require.Equal(t, tc.field, validation.Field)
		})
	}

	t.Run("valid", func(t *testing.T) {
		userID, driverID, start, end, price := valid()
		require.NoError(t, trip.ValidateNewTrip(userID, driverID, start, end, price))
	})

	t.Run("zero coordinates are valid", func(t *testing.T) {
		userID, driverID, _, _, price := valid()
		require.NoError(t, trip.ValidateNewTrip(
			userID, driverID,
			trip.Coordinates{}, trip.Coordinates{}, price,
		))
	})
}
