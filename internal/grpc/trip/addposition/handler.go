package addposition

import (
	"context"

	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	"github.com/chugun223/TripGo/internal/grpc/domainerror"
	"github.com/chugun223/TripGo/internal/grpc/trip/convert"
)

type Handler struct {
	usecase positionCreator
}

func New(usecase positionCreator) *Handler {
	return &Handler{usecase: usecase}
}

func (h *Handler) Handle(ctx context.Context, request *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	input, err := convert.AddPositionInput(request)
	if err != nil {
		return nil, domainerror.Error(err)
	}

	position, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Error(err)
	}

	return convert.Position(position), nil
}
