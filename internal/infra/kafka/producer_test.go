package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/chugun223/TripGo/internal/config"
	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/events"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

type fakeProducer struct {
	records []*kgo.Record
	err     error
}

func (p *fakeProducer) ProduceSync(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
	p.records = append(p.records, records...)
	if p.err != nil {
		return kgo.ProduceResults{{Err: p.err}}
	}
	return kgo.ProduceResults{{}}
}

func testProducer(t *testing.T, client *fakeProducer) (*Producer, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	old := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	t.Cleanup(func() {
		otel.SetMeterProvider(old)
		_ = provider.Shutdown(context.Background())
	})
	metrics, err := telemetry.NewKafkaMetrics()
	require.NoError(t, err)
	return newProducer(client, config.KafkaConfig{
		EventsTopic:         "trip.events.v1",
		DLQTopic:            "trip.commands.v1.dlq",
		EventPublishTimeout: time.Second,
	}, metrics, logger.New("error")), reader
}

func completedTrip() trip.Trip {
	finished := time.Now().UTC()
	return trip.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Price: 1450,
		Status: trip.TripStatusCompleted, StartedAt: finished.Add(-time.Minute), FinishedAt: &finished,
	}
}

func TestPublishTripCompleted(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	oldPropagator := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(old)
		otel.SetTextMapPropagator(oldPropagator)
		_ = provider.Shutdown(context.Background())
	})

	client := &fakeProducer{}
	producer, _ := testProducer(t, client)
	value := completedTrip()

	ctx, span := otel.Tracer("test").Start(context.Background(), "request")
	defer span.End()
	require.NoError(t, producer.PublishTripCompleted(ctx, value))

	require.Len(t, client.records, 1)
	record := client.records[0]
	require.Equal(t, "trip.events.v1", record.Topic)
	require.Equal(t, value.ID.String(), string(record.Key))
	require.Equal(t, "trip.completed", headerValue(record.Headers, "event_type"))
	require.Equal(t, "application/json", headerValue(record.Headers, "content-type"))
	require.NotEmpty(t, headerValue(record.Headers, "event_id"))
	require.NotEmpty(t, headerValue(record.Headers, "traceparent"))

	var event events.TripCompleted
	require.NoError(t, json.Unmarshal(record.Value, &event))
	require.Equal(t, value.ID, event.TripID)
	require.Equal(t, value.UserID, event.UserID)
	require.Equal(t, value.DriverID, event.DriverID)
	require.Equal(t, int64(1450), event.Price)
	require.Equal(t, headerValue(record.Headers, "event_id"), event.EventID.String())
	require.Equal(t, events.TripCompletedType, event.EventType)
	require.Equal(t, trace.SpanContextFromContext(ctx).TraceID().String(), traceIDFromHeader(t, record.Headers))

	var publishSpan tracetest.SpanStub
	for _, item := range exporter.GetSpans() {
		if item.Name == "publish" {
			publishSpan = item
		}
	}
	require.Equal(t, "publish", publishSpan.Name)
	var destination string
	for _, attr := range publishSpan.Attributes {
		if attr.Key == attribute.Key("messaging.destination.name") {
			destination = attr.Value.AsString()
		}
	}
	require.Equal(t, "trip.events.v1", destination)
}

func TestPublishTripCompletedMarksErrorMetric(t *testing.T) {
	client := &fakeProducer{err: errors.New("broker is down")}
	producer, reader := testProducer(t, client)
	require.Error(t, producer.PublishTripCompleted(context.Background(), completedTrip()))

	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &collected))
	require.Equal(t, int64(1), counterValue(collected, "tripgo.events.published", "result", "error"))
}

func TestPublishDLQCopiesHeadersAndAddsMetadata(t *testing.T) {
	client := &fakeProducer{}
	producer, _ := testProducer(t, client)

	message := Message{
		Topic: "trip.commands.v1", Partition: 2, Offset: 17,
		Key: []byte("driver"), Value: []byte(`{"broken":true}`),
		Headers: []kgo.RecordHeader{{Key: "content-type", Value: []byte("application/json")}},
	}
	require.NoError(t, producer.PublishDLQ(context.Background(), message, "invalid_json",
		errors.New("unexpected end of JSON")))

	require.Len(t, client.records, 1)
	record := client.records[0]
	require.Equal(t, "trip.commands.v1.dlq", record.Topic)
	require.Equal(t, "driver", string(record.Key))
	require.Equal(t, message.Value, record.Value)
	require.Equal(t, "invalid_json", headerValue(record.Headers, "dlq.reason"))
	require.Equal(t, "trip.commands.v1", headerValue(record.Headers, "dlq.original_topic"))
	require.Equal(t, "2", headerValue(record.Headers, "dlq.original_partition"))
	require.Equal(t, "17", headerValue(record.Headers, "dlq.original_offset"))
	require.NotEmpty(t, headerValue(record.Headers, "dlq.occurred_at"))
}

func traceIDFromHeader(t *testing.T, headers []kgo.RecordHeader) string {
	t.Helper()
	traceparent := headerValue(headers, "traceparent")
	require.Len(t, traceparent, 55)
	return traceparent[3:35]
}

func counterValue(data metricdata.ResourceMetrics, name, label, value string) int64 {
	var total int64
	for _, scope := range data.ScopeMetrics {
		for _, metricItem := range scope.Metrics {
			if metricItem.Name != name {
				continue
			}
			sum, ok := metricItem.Data.(metricdata.Sum[int64])
			if !ok {
				continue
			}
			for _, point := range sum.DataPoints {
				attr, ok := point.Attributes.Value(attribute.Key(label))
				if ok && attr.AsString() == value {
					total += point.Value
				}
			}
		}
	}
	return total
}
