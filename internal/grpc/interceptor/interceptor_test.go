package interceptor_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/grpc/interceptor"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

const getTripMethod = "/tripgo.trip.v1.TripService/GetTrip"

func TestUnaryRecoverReturnsInternalAndLogsPanic(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))

	info := &grpc.UnaryServerInfo{FullMethod: getTripMethod}
	response, err := interceptor.UnaryServerRecover(log)(
		context.Background(),
		nil,
		info,
		func(context.Context, any) (any, error) { panic("boom") },
	)
	require.Nil(t, response)
	require.Equal(t, codes.Internal, status.Code(err))
	require.Contains(t, logs.String(), "grpc handler panic")
	require.Contains(t, logs.String(), "boom")
}

func TestUnaryMetricsRecordsMethodAndStatus(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	old := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	t.Cleanup(func() {
		otel.SetMeterProvider(old)
		_ = provider.Shutdown(context.Background())
	})
	metrics, err := telemetry.NewRPCMetrics()
	require.NoError(t, err)

	info := &grpc.UnaryServerInfo{FullMethod: getTripMethod}
	_, err = interceptor.UnaryServerMetrics(metrics)(
		context.Background(),
		nil,
		info,
		func(context.Context, any) (any, error) {
			return nil, status.Error(codes.NotFound, "trip not found")
		},
	)
	require.Equal(t, codes.NotFound, status.Code(err))

	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &collected))
	var found bool
	for _, scope := range collected.ScopeMetrics {
		for _, item := range scope.Metrics {
			if item.Name != "rpc.server.duration" {
				continue
			}
			histogram := item.Data.(metricdata.Histogram[float64])
			for _, point := range histogram.DataPoints {
				method, methodOK := point.Attributes.Value(attribute.Key("rpc.method"))
				code, codeOK := point.Attributes.Value(attribute.Key("rpc.grpc.status_code"))
				if methodOK && codeOK && method.AsString() == info.FullMethod && code.AsString() == "NotFound" {
					found = true
				}
			}
		}
	}
	require.True(t, found)
}

func TestUnaryServerTracingExtractsTraceContext(t *testing.T) {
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

	parentCtx, parent := otel.Tracer("test").Start(context.Background(), "parent")
	defer parent.End()
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(parentCtx, carrier)

	incoming := metadata.NewIncomingContext(context.Background(), metadata.MD{
		"traceparent": []string{carrier["traceparent"]},
	})
	info := &grpc.UnaryServerInfo{FullMethod: getTripMethod}
	_, err := interceptor.UnaryServerTracing()(
		incoming,
		nil,
		info,
		func(handlerCtx context.Context, _ any) (any, error) {
			span := trace.SpanFromContext(handlerCtx)
			require.Equal(t, parent.SpanContext().TraceID(), span.SpanContext().TraceID())
			return nil, nil
		},
	)
	require.NoError(t, err)

	var serverSpan tracetest.SpanStub
	for _, span := range exporter.GetSpans() {
		if span.Name == info.FullMethod {
			serverSpan = span
		}
	}
	require.Equal(t, parent.SpanContext().TraceID(), serverSpan.SpanContext.TraceID())
	require.Equal(t, parent.SpanContext().SpanID(), serverSpan.Parent.SpanID())
}

func TestUnaryClientInjectsTraceContext(t *testing.T) {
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

	reader := sdkmetric.NewManualReader()
	meterProvider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	oldMeter := otel.GetMeterProvider()
	otel.SetMeterProvider(meterProvider)
	t.Cleanup(func() {
		otel.SetMeterProvider(oldMeter)
		_ = meterProvider.Shutdown(context.Background())
	})
	metrics, err := telemetry.NewRPCMetrics()
	require.NoError(t, err)

	var outgoing metadata.MD
	err = interceptor.UnaryClient(metrics)(
		context.Background(),
		"/tripgo.push.v1.PushService/SendPush",
		nil,
		nil,
		nil,
		func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
			outgoing, _ = metadata.FromOutgoingContext(ctx)
			return nil
		},
	)
	require.NoError(t, err)
	values := outgoing.Get("traceparent")
	require.Len(t, values, 1)
	require.True(t, strings.HasPrefix(values[0], "00-"))
}
