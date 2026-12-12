package gateway

import "2droundserver/internal/proto"

// FitsReply checks the payload budget with the same field definitions and
// encoding options that Send uses for the session.
func (s *Session) FitsReply(cmd uint16, msg proto.Message) bool {
	fields, ok := s.srv.Schema.Recv[cmd]
	if !ok {
		return false
	}
	payload, err := proto.Encode(s.srv.Codec, fields, msg)
	return err == nil && len(payload) <= proto.MaxPayload
}

// ReplyFieldLimits bounds a single string and array for the configured codec.
func (s *Session) ReplyFieldLimits() (int, int) {
	limit := func(width int) int {
		if width == 1 {
			return 255
		}
		return proto.MaxPayload
	}
	return limit(s.srv.Codec.StrLenBytes), limit(s.srv.Codec.ArrLenBytes)
}
