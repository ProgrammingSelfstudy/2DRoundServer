package game

import (
	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// RegisterGuide handles guide checkpoints, the client's UI flags and combat-state query.
func RegisterGuide(r *gateway.Router, st *store.Store) {
	registerOpeningGuides(r, st)
	r.Handle(10956, func(s *gateway.Session, _ proto.Message) error { return s.Send(10956, proto.Message{}) })
	r.Handle(20063, func(s *gateway.Session, _ proto.Message) error {
		return s.Send(20063, proto.Message{"type_list": []proto.Message{}})
	})
}
