package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

type KafkaMetrics struct {
	PublishDuration  metric.Float64Histogram
	EventsPublished  metric.Int64Counter
	CommandsConsumed metric.Int64Counter

	registration metric.Registration
}

type ConsumerLagProvider interface {
	Lag(ctx context.Context) (int64, error)
}

func NewKafkaMetrics() (*KafkaMetrics, error) {
	meter := otel.Meter("tripgo/kafka")

	publishDuration, err := meter.Float64Histogram(
		"messaging.publish.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of publishing a message to Kafka"),
		metric.WithExplicitBucketBoundaries(0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka publish duration histogram: %w", err)
	}

	eventsPublished, err := meter.Int64Counter(
		"tripgo.events.published",
		metric.WithUnit("{event}"),
		metric.WithDescription("Trip events published to Kafka"),
	)
	if err != nil {
		return nil, fmt.Errorf("create published events counter: %w", err)
	}

	commandsConsumed, err := meter.Int64Counter(
		"tripgo.commands.consumed",
		metric.WithUnit("{command}"),
		metric.WithDescription("Commands consumed from Kafka"),
	)
	if err != nil {
		return nil, fmt.Errorf("create consumed commands counter: %w", err)
	}

	return &KafkaMetrics{
		PublishDuration:  publishDuration,
		EventsPublished:  eventsPublished,
		CommandsConsumed: commandsConsumed,
	}, nil
}

func (m *KafkaMetrics) RegisterConsumerLag(provider ConsumerLagProvider) error {
	meter := otel.Meter("tripgo/kafka")

	lag, err := meter.Int64ObservableGauge(
		"tripgo.consumer.lag",
		metric.WithUnit("{message}"),
		metric.WithDescription("Messages in the trip commands topic not yet consumed by the group"),
	)
	if err != nil {
		return fmt.Errorf("create consumer lag gauge: %w", err)
	}

	registration, err := meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		value, err := provider.Lag(queryCtx)
		if err != nil {
			slog.ErrorContext(ctx, "failed to calculate consumer lag", slog.Any("error", err))
			return nil
		}
		observer.ObserveInt64(lag, value)
		return nil
	}, lag)
	if err != nil {
		return fmt.Errorf("register consumer lag callback: %w", err)
	}

	m.registration = registration
	return nil
}

func (m *KafkaMetrics) Close() error {
	if m.registration == nil {
		return nil
	}
	return m.registration.Unregister()
}
