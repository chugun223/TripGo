package trip

import "github.com/google/uuid"

func ValidateNewTrip(userID, driverID uuid.UUID, startPoint, endPoint Coordinates, price int64) error {
	switch {
	case userID == uuid.Nil:
		return &ValidationError{Field: "user_id", Message: messageNonZeroUUID}
	case driverID == uuid.Nil:
		return &ValidationError{Field: "driver_id", Message: messageNonZeroUUID}
	case !validCoordinate(startPoint.Latitude, 90):
		return &ValidationError{Field: "start_point.latitude", Message: messageLatitudeRange}
	case !validCoordinate(startPoint.Longitude, 180):
		return &ValidationError{Field: "start_point.longitude", Message: messageLongitudeRange}
	case !validCoordinate(endPoint.Latitude, 90):
		return &ValidationError{Field: "end_point.latitude", Message: messageLatitudeRange}
	case !validCoordinate(endPoint.Longitude, 180):
		return &ValidationError{Field: "end_point.longitude", Message: messageLongitudeRange}
	case price < 0:
		return &ValidationError{Field: "price", Message: "must be non-negative"}
	default:
		return nil
	}
}
