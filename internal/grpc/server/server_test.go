package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	grpcserver "github.com/chugun223/TripGo/internal/grpc/server"
	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

func TestServerHealthAndGracefulStop(t *testing.T) {
	metrics, err := telemetry.NewRPCMetrics()
	require.NoError(t, err)

	server, err := grpcserver.New("127.0.0.1:0", logger.New("error"), metrics)
	require.NoError(t, err)
	defer server.Close()

	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve() }()

	conn, err := grpc.NewClient(server.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	response, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, response.GetStatus())

	require.NoError(t, server.Shutdown(ctx))
	require.NoError(t, <-serveErrors)
}
