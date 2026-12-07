package events_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/events"
)

type finishStub struct {
	value trip.Trip
	err   error
}

func (s finishStub) Execute(context.Context, uuid.UUID) (trip.Trip, error) {
	return s.value, s.err
}

type publisherStub struct {
	called bool
	value  trip.Trip
	err    error
}

func (p *publisherStub) PublishTripCompleted(_ context.Context, value trip.Trip) error {
	p.called = true
	p.value = value
	return p.err
}

func completedTrip() trip.Trip {
	finished := time.Now().UTC()
	return trip.Trip{ID: uuid.New(), Status: trip.TripStatusCompleted, FinishedAt: &finished}
}

func TestFinishPublishesCompletedTrip(t *testing.T) {
	value := completedTrip()
	publisher := &publisherStub{}
	result, err := events.NewFinish(finishStub{value: value}, publisher).
		Execute(context.Background(), value.ID)
	require.NoError(t, err)
	require.Equal(t, value, result)
	require.True(t, publisher.called)
	require.Equal(t, value, publisher.value)
}

func TestFinishDoesNotPublishWhenUsecaseFails(t *testing.T) {
	publisher := &publisherStub{}
	expected := errors.New("finish failed")
	_, err := events.NewFinish(finishStub{err: expected}, publisher).
		Execute(context.Background(), uuid.New())
	require.ErrorIs(t, err, expected)
	require.False(t, publisher.called)
}

func TestFinishIgnoresPublishError(t *testing.T) {
	value := completedTrip()
	publisher := &publisherStub{err: errors.New("broker is down")}
	result, err := events.NewFinish(finishStub{value: value}, publisher).
		Execute(context.Background(), value.ID)
	require.NoError(t, err)
	require.Equal(t, value, result)
	require.True(t, publisher.called)
}
