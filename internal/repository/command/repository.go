package command

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chugun223/TripGo/internal/infra/postgres"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

var psql = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

type Repository struct {
	pool    *pgxpool.Pool
	metrics *telemetry.DBMetrics
}

func New(pool *pgxpool.Pool, metrics *telemetry.DBMetrics) *Repository {
	return &Repository{pool: pool, metrics: metrics}
}

func (r *Repository) Claim(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	query, args, err := psql.Insert("processed_commands").
		Columns("command_id", "trip_id").
		Values(commandID, tripID).
		Suffix("ON CONFLICT (command_id) DO NOTHING").
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build claim command query: %w", err)
	}

	executor := postgres.ExecutorWithMetrics(ctx, r.pool, r.metrics)
	tag, err := executor.Exec(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("claim command: %w", err)
	}

	return tag.RowsAffected() == 1, nil
}
