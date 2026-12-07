package watch_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/domain/trip"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/trip/watch"
	"github.com/chugun223/TripGo/internal/hub/positions"
	"github.com/chugun223/TripGo/internal/infra/logger"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type fakeStream struct {
	ctx  context.Context
	sent chan *tripv1.Position
	err  error
}

func (s *fakeStream) Context() context.Context     { return s.ctx }
func (s *fakeStream) SetHeader(metadata.MD) error  { return nil }
func (s *fakeStream) SendHeader(metadata.MD) error { return nil }
func (s *fakeStream) SetTrailer(metadata.MD)       {}
func (s *fakeStream) SendMsg(any) error            { return nil }
func (s *fakeStream) RecvMsg(any) error            { return io.EOF }
func (s *fakeStream) Send(position *tripv1.Position) error {
	s.sent <- position
	return s.err
}

func sampleTrip() trip.Trip {
	return trip.Trip{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		DriverID:  uuid.New(),
		Status:    trip.TripStatusActive,
		StartedAt: time.Now().UTC(),
	}
}

func TestWatchTripPositions(t *testing.T) {
	ctrl := gomock.NewController(t)
	getter := NewMocktripGetter(ctrl)
	value := sampleTrip()
	getter.EXPECT().Execute(gomock.Any(), value.ID).Return(value, nil)

	hub := positions.New(logger.New("error"))
	defer hub.Close()
	stream := &fakeStream{ctx: context.Background(), sent: make(chan *tripv1.Position, 1)}
	done := make(chan error, 1)
	go func() {
		done <- watch.New(getter, hub).Handle(
			&tripv1.WatchTripPositionsRequest{TripId: value.ID.String()},
			stream,
		)
	}()

	require.Eventually(t, func() bool { return hub.SubscriberCount(value.ID) == 1 }, time.Second, 5*time.Millisecond)
	hub.Publish(trip.Position{
		ID: 42, TripID: value.ID,
		Coordinates: trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt:  time.Now().UTC(),
	})

	select {
	case position := <-stream.sent:
		require.Equal(t, int64(42), position.GetId())
	case <-time.After(time.Second):
		t.Fatal("position was not sent")
	}

	hub.CloseTrip(value.ID)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("watch stream was not closed")
	}
}

func TestWatchTripPositionsRejectsCompletedTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	getter := NewMocktripGetter(ctrl)
	value := sampleTrip()
	value.Status = trip.TripStatusCompleted
	getter.EXPECT().Execute(gomock.Any(), value.ID).Return(value, nil)

	hub := positions.New(logger.New("error"))
	defer hub.Close()
	err := watch.New(getter, hub).Handle(
		&tripv1.WatchTripPositionsRequest{TripId: value.ID.String()},
		&fakeStream{ctx: context.Background(), sent: make(chan *tripv1.Position, 1)},
	)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestWatchTripPositionsRejectsUnknownTrip(t *testing.T) {
	ctrl := gomock.NewController(t)
	getter := NewMocktripGetter(ctrl)
	id := uuid.New()
	getter.EXPECT().Execute(gomock.Any(), id).Return(trip.Trip{}, trip.ErrTripNotFound)

	hub := positions.New(logger.New("error"))
	defer hub.Close()
	err := watch.New(getter, hub).Handle(
		&tripv1.WatchTripPositionsRequest{TripId: id.String()},
		&fakeStream{ctx: context.Background(), sent: make(chan *tripv1.Position, 1)},
	)
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestWatchTripPositionsStopsWhenClientDisconnects(t *testing.T) {
	ctrl := gomock.NewController(t)
	getter := NewMocktripGetter(ctrl)
	value := sampleTrip()
	getter.EXPECT().Execute(gomock.Any(), value.ID).Return(value, nil)

	hub := positions.New(logger.New("error"))
	defer hub.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- watch.New(getter, hub).Handle(
			&tripv1.WatchTripPositionsRequest{TripId: value.ID.String()},
			&fakeStream{ctx: ctx, sent: make(chan *tripv1.Position, 1)},
		)
	}()

	require.Eventually(t, func() bool { return hub.SubscriberCount(value.ID) == 1 }, time.Second, 5*time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.Equal(t, codes.Canceled, status.Code(err))
	case <-time.After(time.Second):
		t.Fatal("watch stream did not stop after client disconnect")
	}
}
