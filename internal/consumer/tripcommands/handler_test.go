package tripcommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/chugun223/TripGo/internal/consumer/tripcommands"
	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
	"github.com/chugun223/TripGo/internal/model"
)

const (
	latitudeKey       = "latitude"
	longitudeKey      = "longitude"
	commandsTopicName = "trip.commands.v1"
)

type testMetrics struct {
	metrics *telemetry.KafkaMetrics
	reader  *sdkmetric.ManualReader
}

func newTestMetrics(t *testing.T) testMetrics {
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
	return testMetrics{metrics: metrics, reader: reader}
}

func commandBody(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	payload := map[string]any{
		"command_id": uuid.NewString(),
		"user_id":    uuid.NewString(),
		"driver_id":  uuid.NewString(),
		"start_point": map[string]any{
			latitudeKey:  59.9,
			longitudeKey: 30.3,
		},
		"end_point": map[string]any{
			latitudeKey:  59.8,
			longitudeKey: 30.4,
		},
		"price":     1450,
		"issued_at": "2026-08-24T12:00:00Z",
	}
	if mutate != nil {
		mutate(payload)
	}
	value, err := json.Marshal(payload)
	require.NoError(t, err)
	return value
}

func TestHandlerCreatesTripFromValidCommand(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	body := commandBody(t, func(payload map[string]any) {
		payload["unknown_future_field"] = "ignored"
	})
	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, input model.CreateTripCommandInput) (trip.Trip, error) {
			require.Equal(t, int64(1450), input.Trip.Price)
			return trip.Trip{ID: input.Trip.UserID, Status: trip.TripStatusActive}, nil
		})

	result, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: body})
	require.NoError(t, err)
	require.Equal(t, tripcommands.ResultOK, result)

	var collected metricdata.ResourceMetrics
	require.NoError(t, metrics.reader.Collect(context.Background(), &collected))
	require.Equal(t, int64(1), sumByAttribute(collected, "tripgo.commands.consumed", "result", "ok"))
}

func TestHandlerRecognisesDuplicateCommand(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip.Trip{}, trip.ErrCommandDuplicate)

	result, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: commandBody(t, nil)})
	require.NoError(t, err)
	require.Equal(t, tripcommands.ResultDuplicate, result)

	var collected metricdata.ResourceMetrics
	require.NoError(t, metrics.reader.Collect(context.Background(), &collected))
	require.Equal(t, int64(1), sumByAttribute(collected, "tripgo.commands.consumed", "result", "duplicate"))
}

func TestHandlerSendsInvalidJSONToDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	dlq.EXPECT().PublishDLQ(gomock.Any(), gomock.Any(), "invalid_json", gomock.Any()).Return(nil)

	result, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: []byte("{not-json")})
	require.NoError(t, err)
	require.Equal(t, tripcommands.ResultDLQ, result)

	var collected metricdata.ResourceMetrics
	require.NoError(t, metrics.reader.Collect(context.Background(), &collected))
	require.Equal(t, int64(1), sumByAttribute(collected, "tripgo.commands.consumed", "result", "dlq"))
}

func TestHandlerSendsInvalidCommandToDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	body := commandBody(t, func(payload map[string]any) {
		payload["price"] = -1
	})
	dlq.EXPECT().PublishDLQ(gomock.Any(), gomock.Any(), "invalid_command", gomock.Any()).Return(nil)

	result, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: body})
	require.NoError(t, err)
	require.Equal(t, tripcommands.ResultDLQ, result)
}

func TestHandlerSendsProcessingErrorToDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(trip.Trip{}, errors.New("database is down"))
	dlq.EXPECT().PublishDLQ(gomock.Any(), gomock.Any(), "processing_error", gomock.Any()).Return(nil)

	result, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: commandBody(t, nil)})
	require.NoError(t, err)
	require.Equal(t, tripcommands.ResultDLQ, result)
}

func TestHandlerContinuesKafkaTrace(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	oldProvider := otel.GetTracerProvider()
	oldPropagator := otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(oldProvider)
		otel.SetTextMapPropagator(oldPropagator)
		_ = provider.Shutdown(context.Background())
	})

	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(
		trip.Trip{Status: trip.TripStatusActive}, nil,
	)

	parentCtx, parent := otel.Tracer("test").Start(context.Background(), "parent")
	defer parent.End()
	carrier := kafka.Headers{}
	otel.GetTextMapPropagator().Inject(parentCtx, &carrier)

	_, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: commandBody(t, nil), Headers: carrier})
	require.NoError(t, err)

	var consume tracetest.SpanStub
	for _, span := range exporter.GetSpans() {
		if span.Name == "consume" {
			consume = span
		}
	}
	require.Equal(t, parent.SpanContext().TraceID(), consume.SpanContext.TraceID())
	require.Equal(t, parent.SpanContext().SpanID(), consume.Parent.SpanID())
}

func TestHandlerReturnsErrorWhenDLQPublishFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	dlqErr := errors.New("dlq is down")
	dlq.EXPECT().PublishDLQ(gomock.Any(), gomock.Any(), "invalid_json", gomock.Any()).Return(dlqErr)

	result, err := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error")).
		Handle(context.Background(), kafka.Message{Value: []byte("{not-json")})
	require.ErrorIs(t, err, dlqErr)
	require.Equal(t, tripcommands.ResultDLQ, result)
}

func sumByAttribute(data metricdata.ResourceMetrics, name, label, value string) int64 {
	var total int64
	for _, scope := range data.ScopeMetrics {
		for _, item := range scope.Metrics {
			if item.Name != name {
				continue
			}
			sum, ok := item.Data.(metricdata.Sum[int64])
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
