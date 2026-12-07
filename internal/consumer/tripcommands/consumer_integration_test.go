//go:build integration

package tripcommands_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/chugun223/TripGo/internal/config"
	"github.com/chugun223/TripGo/internal/consumer/tripcommands"
	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/postgres/transaction"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
	commandrepo "github.com/chugun223/TripGo/internal/repository/command"
	triprepo "github.com/chugun223/TripGo/internal/repository/trip"
	commandusecase "github.com/chugun223/TripGo/internal/usecase/trip/command"
)

func TestCommandFromRealTopicCreatesTrip(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	brokersValue := os.Getenv("BROKER_BROKERS")
	if databaseURL == "" || brokersValue == "" {
		t.Skip("integration environment is not configured")
	}
	brokers := strings.Split(brokersValue, ",")

	adminClient, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	require.NoError(t, err)
	admin := kadm.NewClient(adminClient)
	commandsTopic := "trip.commands.v1.test." + strings.ReplaceAll(uuid.NewString(), "-", "")
	dlqTopic := commandsTopic + ".dlq"
	created, err := admin.CreateTopics(context.Background(), 3, 1, nil, commandsTopic, dlqTopic)
	require.NoError(t, err)
	require.NoError(t, created.Error())
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = admin.DeleteTopics(cleanupCtx, commandsTopic, dlqTopic)
		adminClient.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	pool := newSchemaPool(t, ctx, databaseURL)
	dbMetrics, err := telemetry.NewDBMetrics()
	require.NoError(t, err)
	kafkaMetrics, err := telemetry.NewKafkaMetrics()
	require.NoError(t, err)
	defer func() { _ = kafkaMetrics.Close() }()

	trips := triprepo.NewTripRepository(pool, dbMetrics)
	history := triprepo.NewTripStatusHistoryRepository(pool, dbMetrics)
	commands := commandrepo.New(pool, dbMetrics)
	tx := transaction.NewTxManager(pool)
	usecase := commandusecase.New(trips, history, commands, tx)

	kafkaConfig := config.KafkaConfig{
		Brokers:                   brokers,
		EventsTopic:               os.Getenv("TRIP_EVENTS_TOPIC"),
		CommandsTopic:             commandsTopic,
		DLQTopic:                  dlqTopic,
		ConsumerGroup:             "trip-service-test-" + uuid.NewString(),
		ConsumerParallelism:       2,
		EventPublishTimeout:       2 * time.Second,
		ConsumerProcessingTimeout: 5 * time.Second,
	}
	producer, err := kafka.NewProducer(kafkaConfig, kafkaMetrics, logger.New("error"))
	require.NoError(t, err)
	defer producer.Close()
	broker, err := kafka.NewConsumer(kafkaConfig)
	require.NoError(t, err)
	defer broker.Close()

	handler := tripcommands.NewHandler(usecase, producer, kafkaMetrics, logger.New("error"))
	consumer := tripcommands.NewConsumer(broker, handler, 2, 5*time.Second, logger.New("error"))
	require.NoError(t, consumer.Start(ctx))
	t.Cleanup(func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = consumer.Shutdown(shutdownCtx)
	})

	rawProducer, err := kgo.NewClient(kgo.SeedBrokers(kafkaConfig.Brokers...))
	require.NoError(t, err)
	defer rawProducer.Close()

	commandID, driverID := uuid.New(), uuid.New()
	payload := map[string]any{
		"command_id": commandID.String(),
		"user_id":    uuid.NewString(),
		"driver_id":  driverID.String(),
		"start_point": map[string]any{
			latitudeKey:  59.9,
			longitudeKey: 30.3,
		},
		"end_point": map[string]any{
			latitudeKey:  59.8,
			longitudeKey: 30.4,
		},
		"price":     1450,
		"issued_at": time.Now().UTC().Format(time.RFC3339),
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	result := rawProducer.ProduceSync(ctx, &kgo.Record{
		Topic: commandsTopic,
		Key:   []byte(driverID.String()),
		Value: body,
	})
	require.NoError(t, result.FirstErr())

	require.Eventually(t, func() bool {
		var tripID uuid.UUID
		err := pool.QueryRow(ctx,
			"SELECT trip_id FROM processed_commands WHERE command_id = $1",
			commandID,
		).Scan(&tripID)
		if err != nil {
			return false
		}
		var count int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips WHERE id = $1", tripID).Scan(&count); err != nil {
			return false
		}
		return count == 1
	}, 20*time.Second, 100*time.Millisecond)
}

func newSchemaPool(t *testing.T, ctx context.Context, dsn string) *pgxpool.Pool {
	t.Helper()

	admin, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	schema := pgx.Identifier{"lab4_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)

	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)

	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
		admin.Close()
	})

	files, err := filepath.Glob("../../../migrations/*.sql")
	require.NoError(t, err)
	for _, file := range files {
		content, err := os.ReadFile(file)
		require.NoError(t, err)
		up := strings.SplitN(string(content), "-- +goose Down", 2)[0]
		_, err = pool.Exec(ctx, up)
		require.NoError(t, err, "migration %s", file)
	}

	return pool
}
