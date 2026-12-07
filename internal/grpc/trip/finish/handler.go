package finish

import (
	"context"

	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/domainerror"
	"github.com/chugun223/TripGo/internal/grpc/trip/convert"
)

type Handler struct {
	usecase tripFinisher
}

func New(usecase tripFinisher) *Handler {
	return &Handler{usecase: usecase}
}

func (h *Handler) Handle(ctx context.Context, request *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	tripID, err := convert.TripID(request.GetTripId())
	if err != nil {
		return nil, domainerror.Error(err)
	}

	value, err := h.usecase.Execute(ctx, tripID)
	if err != nil {
		return nil, domainerror.Error(err)
	}

	return convert.Trip(value), nil
}
