package list

import (
	"context"

	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/domainerror"
	"github.com/chugun223/TripGo/internal/grpc/trip/convert"
)

type Handler struct {
	usecase positionLister
}

func New(usecase positionLister) *Handler {
	return &Handler{usecase: usecase}
}

func (h *Handler) Handle(ctx context.Context, request *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	tripID, err := convert.TripID(request.GetTripId())
	if err != nil {
		return nil, domainerror.Error(err)
	}

	positions, err := h.usecase.Execute(ctx, tripID)
	if err != nil {
		return nil, domainerror.Error(err)
	}

	items := make([]*tripv1.Position, 0, len(positions))
	for _, position := range positions {
		items = append(items, convert.Position(position))
	}

	return &tripv1.ListPositionsResponse{Positions: items}, nil
}
