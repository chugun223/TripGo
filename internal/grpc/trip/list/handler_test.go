package list_test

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
	"github.com/chugun223/TripGo/internal/grpc/trip/list"
)

func TestListPositions(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockpositionLister(ctrl)
	id := uuid.New()
	positions := []trip.Position{
		{ID: 1, TripID: id, RecordedAt: time.Now().UTC()},
		{ID: 2, TripID: id, RecordedAt: time.Now().UTC()},
	}
	usecase.EXPECT().Execute(gomock.Any(), id).Return(positions, nil)

	response, err := list.New(usecase).Handle(
		context.Background(),
		&tripv1.ListPositionsRequest{TripId: id.String()},
	)
	require.NoError(t, err)
	require.Len(t, response.GetPositions(), 2)
	require.Equal(t, int64(1), response.GetPositions()[0].GetId())
	require.Equal(t, int64(2), response.GetPositions()[1].GetId())
}

func TestListPositionsEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockpositionLister(ctrl)
	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, nil)

	response, err := list.New(usecase).Handle(
		context.Background(),
		&tripv1.ListPositionsRequest{TripId: uuid.NewString()},
	)
	require.NoError(t, err)
	require.Empty(t, response.GetPositions())
}

func TestListPositionsErrors(t *testing.T) {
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
			usecase := NewMockpositionLister(ctrl)
			usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, tc.err)

			response, err := list.New(usecase).Handle(
				context.Background(),
				&tripv1.ListPositionsRequest{TripId: uuid.NewString()},
			)
			require.Nil(t, response)
			require.Equal(t, tc.code, status.Code(err))
		})
	}
}

func TestListPositionsRejectsInvalidID(t *testing.T) {
	ctrl := gomock.NewController(t)
	response, err := list.New(NewMockpositionLister(ctrl)).Handle(
		context.Background(),
		&tripv1.ListPositionsRequest{TripId: "bad"},
	)
	require.Nil(t, response)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
