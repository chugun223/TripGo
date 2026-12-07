package trip

import (
	"context"

	"google.golang.org/grpc"

	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/trip/addposition"
	"github.com/chugun223/TripGo/internal/grpc/trip/create"
	"github.com/chugun223/TripGo/internal/grpc/trip/finish"
	"github.com/chugun223/TripGo/internal/grpc/trip/get"
	"github.com/chugun223/TripGo/internal/grpc/trip/list"
	"github.com/chugun223/TripGo/internal/grpc/trip/watch"
)

type Service struct {
	tripv1.UnimplementedTripServiceServer

	create      *create.Handler
	get         *get.Handler
	finish      *finish.Handler
	addPosition *addposition.Handler
	list        *list.Handler
	watch       *watch.Handler
}

func New(
	createHandler *create.Handler,
	getHandler *get.Handler,
	finishHandler *finish.Handler,
	addPositionHandler *addposition.Handler,
	listHandler *list.Handler,
	watchHandler *watch.Handler,
) *Service {
	return &Service{
		create:      createHandler,
		get:         getHandler,
		finish:      finishHandler,
		addPosition: addPositionHandler,
		list:        listHandler,
		watch:       watchHandler,
	}
}

func (s *Service) CreateTrip(ctx context.Context, request *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.create.Handle(ctx, request)
}

func (s *Service) GetTrip(ctx context.Context, request *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.get.Handle(ctx, request)
}

func (s *Service) FinishTrip(ctx context.Context, request *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.finish.Handle(ctx, request)
}

func (s *Service) AddPosition(ctx context.Context, request *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.addPosition.Handle(ctx, request)
}

func (s *Service) ListPositions(ctx context.Context, request *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.list.Handle(ctx, request)
}

func (s *Service) WatchTripPositions(
	request *tripv1.WatchTripPositionsRequest,
	stream grpc.ServerStreamingServer[tripv1.Position],
) error {
	return s.watch.Handle(request, stream)
}

var _ tripv1.TripServiceServer = (*Service)(nil)
