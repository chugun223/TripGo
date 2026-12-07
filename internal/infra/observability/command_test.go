package observability

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/infra/logger/loggertest"
	"github.com/chugun223/TripGo/internal/infra/telemetry/telemetrytest"
	"github.com/chugun223/TripGo/internal/model"
)

type commandCreateStub struct {
	result trip.Trip
	err    error
	calls  int
}

func (s *commandCreateStub) Execute(
	context.Context,
	model.CreateTripCommandInput,
) (trip.Trip, error) {
	s.calls++
	return s.result, s.err
}

func TestCreateCommandSuccess(t *testing.T) {
	logBuffer := loggertest.Capture(t)
	metrics, reader := telemetrytest.NewTripMetrics(t)

	commandID, tripID := uuid.New(), uuid.New()
	next := &commandCreateStub{result: trip.Trip{ID: tripID, Status: trip.TripStatusActive}}
	decorator := NewCreateCommand(next, metrics, slog.Default())

	result, err := decorator.Execute(
		context.Background(),
		model.CreateTripCommandInput{CommandID: commandID},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ID != tripID {
		t.Fatalf("unexpected trip ID: %s", result.ID)
	}
	if next.calls != 1 {
		t.Fatalf("usecase called %d times, want 1", next.calls)
	}
	if count := telemetrytest.CounterValue(t, reader, "tripgo.trips.created"); count != 1 {
		t.Fatalf("created trips counter = %d, want 1", count)
	}

	found := false
	for _, record := range loggertest.Records(t, logBuffer) {
		if record["msg"] != "trip created from command" {
			continue
		}
		found = true
		if record["command_id"] != commandID.String() || record["trip_id"] != tripID.String() {
			t.Fatalf("unexpected log fields: %v", record)
		}
	}
	if !found {
		t.Fatal("expected trip created from command log")
	}
}

func TestCreateCommandErrorDoesNotIncrementMetric(t *testing.T) {
	metrics, reader := telemetrytest.NewTripMetrics(t)
	expectedErr := errors.New("database unavailable")
	next := &commandCreateStub{err: expectedErr}

	_, err := NewCreateCommand(next, metrics, slog.Default()).Execute(
		context.Background(),
		model.CreateTripCommandInput{CommandID: uuid.New()},
	)
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected %v, got %v", expectedErr, err)
	}
	if count := telemetrytest.CounterValue(t, reader, "tripgo.trips.created"); count != 0 {
		t.Fatalf("created trips counter = %d, want 0", count)
	}
}
