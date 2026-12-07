package create

import (
	"context"

	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/domainerror"
	"github.com/chugun223/TripGo/internal/grpc/trip/convert"
)

type Handler struct {
	usecase tripCreator
}

func New(usecase tripCreator) *Handler {
	return &Handler{usecase: usecase}
}

func (h *Handler) Handle(ctx context.Context, request *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	input, err := convert.CreateTripInput(request)
	if err != nil {
		return nil, domainerror.Error(err)
	}

	createdTrip, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Error(err)
	}

	return convert.Trip(createdTrip), nil
}
