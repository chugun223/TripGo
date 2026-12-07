package domainerror_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/grpc/domainerror"
)

func TestErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code codes.Code
	}{
		{"validation", &trip.ValidationError{Field: "price", Message: "negative"}, codes.InvalidArgument},
		{"not found", trip.ErrTripNotFound, codes.NotFound},
		{"completed", trip.ErrTripCompleted, codes.FailedPrecondition},
		{"driver busy", trip.ErrDriverBusy, codes.AlreadyExists},
		{"unknown", errors.New("secret database details"), codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := domainerror.Error(tc.err)
			require.Equal(t, tc.code, status.Code(err))
			require.NotContains(t, status.Convert(err).Message(), "secret database details")
		})
	}
}
