package container

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/chugun223/TripGo/internal/gateway/push"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
	"github.com/chugun223/TripGo/internal/model"
	"github.com/chugun223/TripGo/internal/worker/positions"
)

type shutdownTestRepository struct {
	trip model.StaleTrip
}

func (r shutdownTestRepository) FindStaleBatch(
	context.Context,
	time.Duration,
	*model.StaleTripCursor,
	int,
) ([]model.StaleTrip, error) {
	return []model.StaleTrip{r.trip}, nil
}

func (r shutdownTestRepository) IsStale(context.Context, uuid.UUID, time.Duration) (bool, error) {
	return true, nil
}

type shutdownTestPush struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *shutdownTestPush) RequestPosition(context.Context, uuid.UUID, uuid.UUID) error {
	p.once.Do(func() { close(p.started) })
	<-p.release
	return nil
}

func TestShutdownWaitsForPositionPoolBeforeClosingResources(t *testing.T) {
	metrics, err := telemetry.NewPositionMetrics()
	require.NoError(t, err)

	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releasePool := func() { releaseOnce.Do(func() { close(release) }) }

	pool, err := positions.New(
		shutdownTestRepository{trip: model.StaleTrip{
			ID:             uuid.New(),
			DriverID:       uuid.New(),
			LastActivityAt: time.Now().Add(-time.Hour),
		}},
		&shutdownTestPush{started: started, release: release},
		positions.Settings{
			CheckInterval:  time.Millisecond,
			StaleAfter:     time.Minute,
			Workers:        1,
			QueueSize:      1,
			BatchSize:      1,
			QueryTimeout:   time.Second,
			RequestTimeout: 10 * time.Second,
		},
		metrics,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	require.NoError(t, err)

	dbPool, err := pgxpool.New(
		context.Background(),
		"postgres://tripgo:tripgo@127.0.0.1:1/tripgo?sslmode=disable",
	)
	require.NoError(t, err)
	t.Cleanup(dbPool.Close)

	rpcMetrics, err := telemetry.NewRPCMetrics()
	require.NoError(t, err)
	pushGateway, err := push.New("127.0.0.1:1", time.Second, rpcMetrics)
	require.NoError(t, err)

	ctr := &Container{
		dbPool:          dbPool,
		tripMetrics:     &telemetry.TripMetrics{},
		positionMetrics: metrics,
		positions:       pool,
		push:            pushGateway,
		closeDone:       make(chan struct{}),
	}
	t.Cleanup(func() {
		releasePool()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = ctr.Shutdown(ctx)
	})

	require.NoError(t, ctr.Start(context.Background()))

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not become busy")
	}

	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	require.ErrorIs(t, ctr.Shutdown(expired), context.DeadlineExceeded)

	select {
	case <-ctr.closeDone:
		t.Fatal("resources were closed before position pool stopped")
	case <-time.After(500 * time.Millisecond):
	}

	releasePool()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	require.NoError(t, ctr.Shutdown(shutdownCtx))

	select {
	case <-ctr.closeDone:
	case <-shutdownCtx.Done():
		t.Fatal("resources were not closed after position pool stopped")
	}
}
