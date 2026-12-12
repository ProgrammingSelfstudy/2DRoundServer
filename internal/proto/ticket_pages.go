package proto

// TicketListPage reads tickets before the supplied ID, newest first.
// TicketHistoryPage reads messages in chronological order after the cursor. A
// positive UTF-8 byte offset resumes inside that same message. A zero next_id ends a page chain.
const (
	TicketListPage    uint16 = 10815
	TicketHistoryPage uint16 = 10816
)

func registerTicketPages(s *Schema) {
	s.Send[TicketListPage] = []Field{{Name: "before_id", Type: "uint32"}}
	s.Recv[TicketListPage] = []Field{s.Recv[10813][0], {Name: "next_id", Type: "uint32"}}
	s.Send[TicketHistoryPage] = []Field{{Name: "id", Type: "uint32"}, {Name: "after_id", Type: "uint64"}, {Name: "offset", Type: "uint32"}}
	s.Recv[TicketHistoryPage] = []Field{{Name: "id", Type: "uint32"}, {Name: "next_id", Type: "uint64"}, {Name: "next_offset", Type: "uint32"}, {Name: "messages", Type: "array", Fields: []Field{
		{Name: "id", Type: "uint64"}, {Name: "kind", Type: "uint8"}, {Name: "at", Type: "uint32"}, {Name: "content", Type: "string"},
	}}}
}
