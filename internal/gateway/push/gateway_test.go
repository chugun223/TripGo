package push_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/gateway/push"
	pushv1 "github.com/chugun223/TripGo/internal/generated/pushv1"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

type fakePushServer struct {
	pushv1.UnimplementedPushServiceServer
	request *pushv1.SendPushRequest
	err     error
}

func (s *fakePushServer) SendPush(_ context.Context, request *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	s.request = request
	if s.err != nil {
		return nil, s.err
	}
	return &pushv1.SendPushResponse{}, nil
}

func startPushServer(t *testing.T, implementation *fakePushServer) (string, func()) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	server := grpc.NewServer()
	pushv1.RegisterPushServiceServer(server, implementation)
	go func() { _ = server.Serve(listener) }()

	return listener.Addr().String(), func() {
		server.Stop()
		_ = listener.Close()
	}
}

func TestRequestPositionSendsGRPCRequest(t *testing.T) {
	implementation := &fakePushServer{}
	metrics, err := telemetry.NewRPCMetrics()
	require.NoError(t, err)
	address, stop := startPushServer(t, implementation)
	defer stop()

	gateway, err := push.New(address, time.Second, metrics)
	require.NoError(t, err)
	defer gateway.Close()

	driverID, tripID := uuid.New(), uuid.New()
	require.NoError(t, gateway.RequestPosition(context.Background(), driverID, tripID))

	require.NotNil(t, implementation.request)
	require.NotEmpty(t, implementation.request.GetRequestId())
	require.Equal(t, driverID.String(), implementation.request.GetRecipientId())
	require.Equal(t, pushv1.PushKind_PUSH_KIND_REQUEST_POSITION, implementation.request.GetKind())
	require.Equal(t, tripID.String(), implementation.request.GetData()["trip_id"])
}

func TestRequestPositionReturnsGRPCStatus(t *testing.T) {
	implementation := &fakePushServer{err: status.Error(codes.Unavailable, "push is down")}
	metrics, err := telemetry.NewRPCMetrics()
	require.NoError(t, err)
	address, stop := startPushServer(t, implementation)
	defer stop()

	gateway, err := push.New(address, time.Second, metrics)
	require.NoError(t, err)
	defer gateway.Close()

	err = gateway.RequestPosition(context.Background(), uuid.New(), uuid.New())
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, status.Code(err))
}
