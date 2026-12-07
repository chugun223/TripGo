package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/chugun223/TripGo/internal/config"
	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/events"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

type syncProducer interface {
	ProduceSync(ctx context.Context, records ...*kgo.Record) kgo.ProduceResults
}

type Producer struct {
	client  syncProducer
	topic   string
	dlq     string
	timeout time.Duration
	metrics *telemetry.KafkaMetrics
	log     *slog.Logger
}

func NewProducer(cfg config.KafkaConfig, metrics *telemetry.KafkaMetrics, log *slog.Logger) (*Producer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerLinger(0),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka producer: %w", err)
	}

	return newProducer(client, cfg, metrics, log), nil
}

func newProducer(client syncProducer, cfg config.KafkaConfig, metrics *telemetry.KafkaMetrics,
	log *slog.Logger,
) *Producer {
	return &Producer{
		client:  client,
		topic:   cfg.EventsTopic,
		dlq:     cfg.DLQTopic,
		timeout: cfg.EventPublishTimeout,
		metrics: metrics,
		log:     log,
	}
}

func (p *Producer) PublishTripCompleted(ctx context.Context, value trip.Trip) error {
	event, err := events.NewTripCompleted(value, time.Now())
	if err != nil {
		p.recordPublished(ctx, events.TripCompletedType, "error")
		p.log.ErrorContext(ctx, "failed to build trip completed event", slog.Any("error", err))
		return err
	}

	payload, err := json.Marshal(event)
	if err != nil {
		p.recordPublished(ctx, events.TripCompletedType, "error")
		p.log.ErrorContext(ctx, "failed to encode trip completed event", slog.Any("error", err))
		return fmt.Errorf("encode trip completed event: %w", err)
	}

	ctx, span := otel.Tracer("tripgo/kafka").Start(
		ctx,
		"publish",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", p.topic),
			attribute.String("messaging.operation.name", "publish"),
			attribute.String("messaging.message.id", event.EventID.String()),
		),
	)
	defer span.End()

	headers := Headers{
		{Key: "event_type", Value: []byte(event.EventType)},
		{Key: "event_id", Value: []byte(event.EventID.String())},
		{Key: "content-type", Value: []byte("application/json")},
	}
	otel.GetTextMapPropagator().Inject(ctx, &headers)

	record := &kgo.Record{
		Topic:   p.topic,
		Key:     []byte(event.TripID.String()),
		Value:   payload,
		Headers: headers,
	}

	start := time.Now()
	produceErr := p.produce(ctx, record)
	p.metrics.PublishDuration.Record(
		ctx,
		time.Since(start).Seconds(),
		metric.WithAttributes(attribute.String("messaging.destination.name", p.topic)),
	)

	result := "ok"
	if produceErr != nil {
		result = "error"
		span.RecordError(produceErr)
		span.SetStatus(codes.Error, "publish trip completed event")
		p.log.ErrorContext(
			ctx,
			"failed to publish trip completed event",
			slog.String("trip_id", value.ID.String()),
			slog.String("event_id", event.EventID.String()),
			slog.Any("error", produceErr),
		)
	}
	p.recordPublished(ctx, event.EventType, result)

	if produceErr != nil {
		return fmt.Errorf("publish trip completed event: %w", produceErr)
	}
	return nil
}

func (p *Producer) PublishDLQ(ctx context.Context, message Message, reason string, cause error) error {
	headers := make(Headers, 0, len(message.Headers)+6)
	for _, header := range message.Headers {
		headers = append(headers, kgo.RecordHeader{Key: header.Key, Value: header.Value})
	}
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.reason", Value: []byte(reason)},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(cause.Error())},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(message.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(fmt.Sprintf("%d", message.Partition))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(fmt.Sprintf("%d", message.Offset))},
		kgo.RecordHeader{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339Nano))},
	)

	ctx, span := otel.Tracer("tripgo/kafka").Start(
		ctx,
		"publish dlq",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", p.dlqTopic()),
			attribute.String("messaging.operation.name", "publish"),
		),
	)
	defer span.End()

	otel.GetTextMapPropagator().Inject(ctx, &headers)

	record := &kgo.Record{
		Topic:   p.dlqTopic(),
		Key:     message.Key,
		Value:   message.Value,
		Headers: headers,
	}
	start := time.Now()
	err := p.produce(ctx, record)
	p.metrics.PublishDuration.Record(
		ctx,
		time.Since(start).Seconds(),
		metric.WithAttributes(attribute.String("messaging.destination.name", p.dlqTopic())),
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "publish dead letter")
		logger.WithTrace(ctx, p.log).ErrorContext(
			ctx,
			"failed to publish dead letter",
			slog.String("original_topic", message.Topic),
			slog.Int64("original_offset", message.Offset),
			slog.Any("error", err),
		)
		return fmt.Errorf("publish dead letter: %w", err)
	}
	return nil
}

func (p *Producer) dlqTopic() string {
	return p.dlq
}

func (p *Producer) recordPublished(ctx context.Context, eventType, result string) {
	p.metrics.EventsPublished.Add(
		ctx,
		1,
		metric.WithAttributes(
			attribute.String("event_type", eventType),
			attribute.String("result", result),
		),
	)
}

func (p *Producer) produce(ctx context.Context, record *kgo.Record) error {
	produceCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	results := p.client.ProduceSync(produceCtx, record)
	return results.FirstErr()
}

func (p *Producer) Close() {
	if client, ok := p.client.(*kgo.Client); ok {
		client.Close()
	}
}
