package push

import (
	"context"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pushv1 "github.com/chugun223/TripGo/internal/generated/pushv1"
	"github.com/chugun223/TripGo/internal/grpc/interceptor"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

type Gateway struct {
	conn    *grpc.ClientConn
	client  pushv1.PushServiceClient
	timeout time.Duration
}

func New(addr string, timeout time.Duration, metrics *telemetry.RPCMetrics) (*Gateway, error) {
	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(interceptor.UnaryClient(metrics)),
	)
	if err != nil {
		return nil, err
	}

	return &Gateway{
		conn:    conn,
		client:  pushv1.NewPushServiceClient(conn),
		timeout: timeout,
	}, nil
}

func (g *Gateway) RequestPosition(ctx context.Context, driverID, tripID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	_, err := g.client.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	return err
}

func (g *Gateway) Close() {
	if g.conn != nil {
		_ = g.conn.Close()
	}
}
