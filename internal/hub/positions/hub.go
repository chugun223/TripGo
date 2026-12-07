package positions

import (
	"context"
	"log/slog"
	"sync"

	"github.com/google/uuid"

	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/model"
)

const defaultBufferSize = 64

type Hub struct {
	mu            sync.Mutex
	log           *slog.Logger
	bufferSize    int
	subscriptions map[uuid.UUID]map[*Subscription]struct{}
	finished      map[uuid.UUID]struct{}
	closed        bool
}

type Subscription struct {
	hub  *Hub
	id   uuid.UUID
	ch   chan trip.Position
	once sync.Once
}

func New(log *slog.Logger) *Hub {
	return &Hub{
		log:           log,
		bufferSize:    defaultBufferSize,
		subscriptions: make(map[uuid.UUID]map[*Subscription]struct{}),
		finished:      make(map[uuid.UUID]struct{}),
	}
}

func (h *Hub) Subscribe(tripID uuid.UUID) (*Subscription, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return nil, false
	}
	if _, done := h.finished[tripID]; done {
		return nil, false
	}

	subscription := &Subscription{
		hub: h,
		id:  tripID,
		ch:  make(chan trip.Position, h.bufferSize),
	}
	if h.subscriptions[tripID] == nil {
		h.subscriptions[tripID] = make(map[*Subscription]struct{})
	}
	h.subscriptions[tripID][subscription] = struct{}{}
	return subscription, true
}

func (h *Hub) Publish(position trip.Position) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}

	for subscription := range h.subscriptions[position.TripID] {
		select {
		case subscription.ch <- position:
		default:
			h.log.Warn(
				"closing slow position subscriber",
				slog.String("trip_id", position.TripID.String()),
			)
			h.removeLocked(subscription)
		}
	}
}

func (h *Hub) SubscriberCount(tripID uuid.UUID) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subscriptions[tripID])
}

func (h *Hub) CloseTrip(tripID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.finished[tripID] = struct{}{}
	for subscription := range h.subscriptions[tripID] {
		h.removeLocked(subscription)
	}
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.closed = true
	for _, subscriptions := range h.subscriptions {
		for subscription := range subscriptions {
			h.removeLocked(subscription)
		}
	}
	h.subscriptions = make(map[uuid.UUID]map[*Subscription]struct{})
}

func (h *Hub) unsubscribe(subscription *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(subscription)
}

func (h *Hub) removeLocked(subscription *Subscription) {
	subscriptions := h.subscriptions[subscription.id]
	if _, exists := subscriptions[subscription]; !exists {
		return
	}
	delete(subscriptions, subscription)
	if len(subscriptions) == 0 {
		delete(h.subscriptions, subscription.id)
	}
	subscription.once.Do(func() { close(subscription.ch) })
}

func (s *Subscription) Positions() <-chan trip.Position {
	return s.ch
}

func (s *Subscription) Close() {
	s.hub.unsubscribe(s)
}

type PositionCreator interface {
	Execute(ctx context.Context, input model.CreatePositionInput) (trip.Position, error)
}

type CreatePosition struct {
	next PositionCreator
	hub  *Hub
}

func NewCreatePosition(next PositionCreator, hub *Hub) *CreatePosition {
	return &CreatePosition{next: next, hub: hub}
}

func (c *CreatePosition) Execute(ctx context.Context, input model.CreatePositionInput) (trip.Position, error) {
	position, err := c.next.Execute(ctx, input)
	if err != nil {
		return trip.Position{}, err
	}
	c.hub.Publish(position)
	return position, nil
}

type FinishExecutor interface {
	Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error)
}

type Finish struct {
	next FinishExecutor
	hub  *Hub
}

func NewFinish(next FinishExecutor, hub *Hub) *Finish {
	return &Finish{next: next, hub: hub}
}

func (f *Finish) Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error) {
	result, err := f.next.Execute(ctx, id)
	if err != nil {
		return trip.Trip{}, err
	}
	f.hub.CloseTrip(result.ID)
	return result, nil
}
