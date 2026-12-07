package positions_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/hub/positions"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/model"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func samplePosition(tripID uuid.UUID) trip.Position {
	return trip.Position{
		ID:          1,
		TripID:      tripID,
		Coordinates: trip.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt:  time.Now().UTC(),
	}
}

func TestPublishReachesEverySubscriber(t *testing.T) {
	hub := positions.New(logger.New("error"))
	defer hub.Close()

	tripID := uuid.New()
	first, ok := hub.Subscribe(tripID)
	require.True(t, ok)
	defer first.Close()
	second, ok := hub.Subscribe(tripID)
	require.True(t, ok)
	defer second.Close()

	position := samplePosition(tripID)
	hub.Publish(position)

	require.Equal(t, position, <-first.Positions())
	require.Equal(t, position, <-second.Positions())
}

func TestCloseTripClosesSubscriptionsAndRejectsNewOnes(t *testing.T) {
	hub := positions.New(logger.New("error"))
	defer hub.Close()

	tripID := uuid.New()
	subscription, ok := hub.Subscribe(tripID)
	require.True(t, ok)
	hub.CloseTrip(tripID)

	_, open := <-subscription.Positions()
	require.False(t, open)

	_, ok = hub.Subscribe(tripID)
	require.False(t, ok)
}

func TestSlowSubscriberDoesNotBlockFastSubscriber(t *testing.T) {
	hub := positions.New(logger.New("error"))
	defer hub.Close()

	tripID := uuid.New()
	fast, ok := hub.Subscribe(tripID)
	require.True(t, ok)
	defer fast.Close()
	slow, ok := hub.Subscribe(tripID)
	require.True(t, ok)

	position := samplePosition(tripID)
	for i := 0; i < 65; i++ {
		hub.Publish(position)
		if i < 64 {
			require.Equal(t, position, <-fast.Positions())
		}
	}

	hub.Publish(position)
	require.Equal(t, position, <-fast.Positions())
	require.Equal(t, 1, hub.SubscriberCount(tripID))

	_, open := <-slow.Positions()
	require.True(t, open)
	for i := 0; i < 63; i++ {
		<-slow.Positions()
	}
	_, open = <-slow.Positions()
	require.False(t, open)
}

func TestSlowSubscriberIsClosedAfterBufferOverflow(t *testing.T) {
	hub := positions.New(logger.New("error"))
	defer hub.Close()

	tripID := uuid.New()
	subscription, ok := hub.Subscribe(tripID)
	require.True(t, ok)

	for i := 0; i < 65; i++ {
		hub.Publish(samplePosition(tripID))
	}

	for i := 0; i < 64; i++ {
		_, open := <-subscription.Positions()
		require.True(t, open)
	}
	_, open := <-subscription.Positions()
	require.False(t, open)
	require.Zero(t, hub.SubscriberCount(tripID))
}

func TestCloseStopsAllSubscriptions(t *testing.T) {
	hub := positions.New(logger.New("error"))
	first, ok := hub.Subscribe(uuid.New())
	require.True(t, ok)
	second, ok := hub.Subscribe(uuid.New())
	require.True(t, ok)

	hub.Close()

	_, open := <-first.Positions()
	require.False(t, open)
	_, open = <-second.Positions()
	require.False(t, open)

	_, ok = hub.Subscribe(uuid.New())
	require.False(t, ok)
}

type createStub struct {
	position trip.Position
	err      error
}

func (s createStub) Execute(context.Context, model.CreatePositionInput) (trip.Position, error) {
	return s.position, s.err
}

func TestCreatePositionDecoratorPublishesPosition(t *testing.T) {
	hub := positions.New(logger.New("error"))
	defer hub.Close()

	tripID := uuid.New()
	subscription, ok := hub.Subscribe(tripID)
	require.True(t, ok)
	defer subscription.Close()

	position := samplePosition(tripID)
	_, err := positions.NewCreatePosition(createStub{position: position}, hub).
		Execute(context.Background(), model.CreatePositionInput{TripID: tripID})
	require.NoError(t, err)
	require.Equal(t, position, <-subscription.Positions())
}

type finishStub struct {
	value trip.Trip
	err   error
}

func (s finishStub) Execute(context.Context, uuid.UUID) (trip.Trip, error) {
	return s.value, s.err
}

func TestFinishDecoratorClosesTripStream(t *testing.T) {
	hub := positions.New(logger.New("error"))
	defer hub.Close()

	value := trip.Trip{ID: uuid.New(), Status: trip.TripStatusCompleted}
	subscription, ok := hub.Subscribe(value.ID)
	require.True(t, ok)

	_, err := positions.NewFinish(finishStub{value: value}, hub).
		Execute(context.Background(), value.ID)
	require.NoError(t, err)

	_, open := <-subscription.Positions()
	require.False(t, open)
}
