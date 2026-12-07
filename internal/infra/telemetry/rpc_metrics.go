package telemetry

import (
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

type RPCMetrics struct {
	ServerDuration metric.Float64Histogram
	ClientDuration metric.Float64Histogram
}

func NewRPCMetrics() (*RPCMetrics, error) {
	meter := otel.Meter("tripgo/grpc")

	buckets := []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

	serverDuration, err := meter.Float64Histogram(
		"rpc.server.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of incoming gRPC requests"),
		metric.WithExplicitBucketBoundaries(buckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("create gRPC server duration histogram: %w", err)
	}

	clientDuration, err := meter.Float64Histogram(
		"rpc.client.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of outgoing gRPC requests"),
		metric.WithExplicitBucketBoundaries(buckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("create gRPC client duration histogram: %w", err)
	}

	return &RPCMetrics{ServerDuration: serverDuration, ClientDuration: clientDuration}, nil
}
