package tripcommands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
	"github.com/chugun223/TripGo/internal/model"
)

type Result string

const (
	ResultOK        Result = "ok"
	ResultDuplicate Result = "duplicate"
	ResultDLQ       Result = "dlq"

	messageNonZeroUUID = "must be a nonzero UUID"
)

type Handler struct {
	usecase commandExecutor
	dlq     dlqPublisher
	metrics *telemetry.KafkaMetrics
	log     *slog.Logger
}

func NewHandler(
	usecase commandExecutor,
	dlq dlqPublisher,
	metrics *telemetry.KafkaMetrics,
	log *slog.Logger,
) *Handler {
	return &Handler{usecase: usecase, dlq: dlq, metrics: metrics, log: log}
}

func (h *Handler) Handle(ctx context.Context, message kafka.Message) (Result, error) {
	headers := kafka.Headers(message.Headers)
	ctx = otel.GetTextMapPropagator().Extract(ctx, &headers)
	ctx, span := otel.Tracer("tripgo/kafka").Start(
		ctx,
		"consume",
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", message.Topic),
			attribute.String("messaging.operation.name", "process"),
			attribute.Int64("messaging.kafka.offset", message.Offset),
		),
	)
	defer span.End()

	var payload createTripCommand
	if err := json.Unmarshal(message.Value, &payload); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "decode command")
		return h.deadLetter(ctx, message, "invalid_json", fmt.Errorf("decode command: %w", err))
	}

	input, err := payload.toInput()
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "validate command")
		return h.deadLetter(ctx, message, "invalid_command", err)
	}

	tripResult, err := h.usecase.Execute(ctx, input)
	switch {
	case err == nil:
		h.metrics.CommandsConsumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", string(ResultOK))))
		logger.WithTrace(ctx, h.log).InfoContext(
			ctx,
			"trip command processed",
			slog.String("command_id", input.CommandID.String()),
			slog.String("trip_id", tripResult.ID.String()),
		)
		return ResultOK, nil

	case errors.Is(err, trip.ErrCommandDuplicate):
		h.metrics.CommandsConsumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", string(ResultDuplicate))))
		logger.WithTrace(ctx, h.log).InfoContext(
			ctx,
			"trip command duplicate ignored",
			slog.String("command_id", input.CommandID.String()),
		)
		return ResultDuplicate, nil

	default:
		span.RecordError(err)
		span.SetStatus(codes.Error, "process command")
		return h.deadLetter(ctx, message, "processing_error", err)
	}
}

func (h *Handler) deadLetter(ctx context.Context, message kafka.Message, reason string, cause error) (Result, error) {
	if err := h.dlq.PublishDLQ(ctx, message, reason, cause); err != nil {
		h.log.ErrorContext(
			ctx,
			"failed to publish command to DLQ",
			slog.String("reason", reason),
			slog.Any("error", err),
		)
		return ResultDLQ, err
	}

	h.metrics.CommandsConsumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", string(ResultDLQ))))
	logger.WithTrace(ctx, h.log).ErrorContext(
		ctx,
		"trip command sent to DLQ",
		slog.String("reason", reason),
		slog.String("topic", message.Topic),
		slog.Int("partition", int(message.Partition)),
		slog.Int64("offset", message.Offset),
		slog.Any("error", cause),
	)
	return ResultDLQ, nil
}

type createTripCommand struct {
	CommandID  *uuid.UUID          `json:"command_id"`
	UserID     *uuid.UUID          `json:"user_id"`
	DriverID   *uuid.UUID          `json:"driver_id"`
	StartPoint *coordinatesCommand `json:"start_point"`
	EndPoint   *coordinatesCommand `json:"end_point"`
	Price      *int64              `json:"price"`
	IssuedAt   *time.Time          `json:"issued_at"`
}

type coordinatesCommand struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func (c createTripCommand) toInput() (model.CreateTripCommandInput, error) {
	switch {
	case c.CommandID == nil || *c.CommandID == uuid.Nil:
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "command_id", Message: messageNonZeroUUID,
		}
	case c.UserID == nil || *c.UserID == uuid.Nil:
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "user_id", Message: messageNonZeroUUID,
		}
	case c.DriverID == nil || *c.DriverID == uuid.Nil:
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "driver_id", Message: messageNonZeroUUID,
		}
	case c.StartPoint == nil || c.EndPoint == nil:
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "coordinates", Message: "start_point and end_point are required",
		}
	case c.StartPoint.Latitude == nil || c.StartPoint.Longitude == nil ||
		c.EndPoint.Latitude == nil || c.EndPoint.Longitude == nil:
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "coordinates", Message: "each point must have latitude and longitude",
		}
	case c.Price == nil:
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "price", Message: "is required",
		}
	case c.IssuedAt == nil || c.IssuedAt.IsZero():
		return model.CreateTripCommandInput{}, &trip.ValidationError{
			Field: "issued_at", Message: "is required",
		}
	}

	input := model.CreateTripCommandInput{
		CommandID: *c.CommandID,
		Trip: model.CreateTripInput{
			UserID:   *c.UserID,
			DriverID: *c.DriverID,
			StartPoint: trip.Coordinates{
				Latitude:  *c.StartPoint.Latitude,
				Longitude: *c.StartPoint.Longitude,
			},
			EndPoint: trip.Coordinates{
				Latitude:  *c.EndPoint.Latitude,
				Longitude: *c.EndPoint.Longitude,
			},
			Price: *c.Price,
		},
	}

	if err := trip.ValidateNewTrip(
		input.Trip.UserID,
		input.Trip.DriverID,
		input.Trip.StartPoint,
		input.Trip.EndPoint,
		input.Trip.Price,
	); err != nil {
		return model.CreateTripCommandInput{}, err
	}

	return input, nil
}
