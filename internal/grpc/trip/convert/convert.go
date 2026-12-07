package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chugun223/TripGo/internal/domain/trip"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/model"
)

func Trip(value trip.Trip) *tripv1.Trip {
	return &tripv1.Trip{
		Id:       value.ID.String(),
		UserId:   value.UserID.String(),
		DriverId: value.DriverID.String(),
		StartPoint: &tripv1.Coordinates{
			Latitude:  value.StartPoint.Latitude,
			Longitude: value.StartPoint.Longitude,
		},
		EndPoint: &tripv1.Coordinates{
			Latitude:  value.EndPoint.Latitude,
			Longitude: value.EndPoint.Longitude,
		},
		Price:          value.Price,
		Status:         status(value.Status),
		StartedAt:      timestamp(value.StartedAt),
		FinishedAt:     optionalTimestamp(value.FinishedAt),
		LastPositionAt: optionalTimestamp(value.LastPositionAt),
	}
}

func Position(value trip.Position) *tripv1.Position {
	return &tripv1.Position{
		Id:     value.ID,
		TripId: value.TripID.String(),
		Coordinates: &tripv1.Coordinates{
			Latitude:  value.Coordinates.Latitude,
			Longitude: value.Coordinates.Longitude,
		},
		RecordedAt: timestamp(value.RecordedAt),
	}
}

func CreateTripInput(request *tripv1.CreateTripRequest) (model.CreateTripInput, error) {
	userID, err := parseUUID(request.GetUserId(), "user_id")
	if err != nil {
		return model.CreateTripInput{}, err
	}
	driverID, err := parseUUID(request.GetDriverId(), "driver_id")
	if err != nil {
		return model.CreateTripInput{}, err
	}
	if request.GetStartPoint() == nil || request.GetEndPoint() == nil {
		return model.CreateTripInput{}, &trip.ValidationError{
			Field:   "coordinates",
			Message: "start_point and end_point are required",
		}
	}

	input := model.CreateTripInput{
		UserID:   userID,
		DriverID: driverID,
		StartPoint: trip.Coordinates{
			Latitude:  request.GetStartPoint().GetLatitude(),
			Longitude: request.GetStartPoint().GetLongitude(),
		},
		EndPoint: trip.Coordinates{
			Latitude:  request.GetEndPoint().GetLatitude(),
			Longitude: request.GetEndPoint().GetLongitude(),
		},
		Price: request.GetPrice(),
	}
	if err := trip.ValidateNewTrip(
		input.UserID,
		input.DriverID,
		input.StartPoint,
		input.EndPoint,
		input.Price,
	); err != nil {
		return model.CreateTripInput{}, err
	}
	return input, nil
}

func AddPositionInput(request *tripv1.AddPositionRequest) (model.CreatePositionInput, error) {
	tripID, err := TripID(request.GetTripId())
	if err != nil {
		return model.CreatePositionInput{}, err
	}
	if request.GetCoordinates() == nil {
		return model.CreatePositionInput{}, &trip.ValidationError{
			Field:   "coordinates",
			Message: "is required",
		}
	}
	if request.GetRecordedAt() == nil ||
		(request.GetRecordedAt().GetSeconds() == 0 && request.GetRecordedAt().GetNanos() == 0) {
		return model.CreatePositionInput{}, &trip.ValidationError{
			Field:   "recorded_at",
			Message: "is required",
		}
	}

	return model.CreatePositionInput{
		TripID: tripID,
		Coordinates: trip.Coordinates{
			Latitude:  request.GetCoordinates().GetLatitude(),
			Longitude: request.GetCoordinates().GetLongitude(),
		},
		RecordedAt: request.GetRecordedAt().AsTime().UTC(),
	}, nil
}

func TripID(value string) (uuid.UUID, error) {
	return parseUUID(value, "trip_id")
}

func parseUUID(value, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, &trip.ValidationError{
			Field:   field,
			Message: "must be a nonzero UUID",
		}
	}
	return id, nil
}

func status(value trip.TripStatus) tripv1.TripStatus {
	switch value {
	case trip.TripStatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case trip.TripStatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value.UTC())
}

func optionalTimestamp(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamp(*value)
}
