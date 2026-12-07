package watch

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/domain/trip"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/domainerror"
	"github.com/chugun223/TripGo/internal/grpc/trip/convert"
)

type Handler struct {
	trips tripGetter
	hub   positionHub
}

func New(trips tripGetter, hub positionHub) *Handler {
	return &Handler{trips: trips, hub: hub}
}

func (h *Handler) Handle(
	request *tripv1.WatchTripPositionsRequest,
	stream grpc.ServerStreamingServer[tripv1.Position],
) error {
	ctx := stream.Context()
	tripID, err := convert.TripID(request.GetTripId())
	if err != nil {
		return domainerror.Error(err)
	}

	value, err := h.trips.Execute(ctx, tripID)
	if err != nil {
		return domainerror.Error(err)
	}
	if value.Status != trip.TripStatusActive {
		return domainerror.Error(trip.ErrTripCompleted)
	}

	subscription, ok := h.hub.Subscribe(tripID)
	if !ok {
		return status.Error(codes.FailedPrecondition, "trip is already completed")
	}
	defer subscription.Close()

	for {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case position, open := <-subscription.Positions():
			if !open {
				return nil
			}
			if err := stream.Send(convert.Position(position)); err != nil {
				return err
			}
		}
	}
}
