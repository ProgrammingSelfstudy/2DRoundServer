package proto

const (
	H5MarketView  uint16 = 60722
	H5MarketOrder uint16 = 60723
	H5PeakView    uint16 = 60724
	H5PeakAction  uint16 = 60725
	H5TrialView   uint16 = 60726
	H5TrialAction uint16 = 60727
)

func registerH5Competition(s *Schema) {
	reply := []Field{{Name: "code", Type: "uint8"}, {Name: "msg", Type: "string"}, {Name: "data", Type: "string"}}
	s.Send[H5MarketView] = []Field{{Name: "view", Type: "uint8"}, {Name: "before", Type: "uint64"}}
	s.Send[H5MarketOrder] = []Field{
		{Name: "action", Type: "uint8"}, {Name: "subject", Type: "uint64"},
		{Name: "quantity", Type: "uint16"}, {Name: "price", Type: "uint32"}, {Name: "request_id", Type: "string"},
	}
	s.Send[H5PeakView] = nil
	s.Send[H5PeakAction] = []Field{{Name: "action", Type: "uint8"}, {Name: "season", Type: "uint32"}, {Name: "opponent", Type: "uint32"}}
	s.Send[H5TrialView] = []Field{{Name: "kind", Type: "uint8"}, {Name: "argument", Type: "uint32"}}
	s.Send[H5TrialAction] = []Field{{Name: "kind", Type: "uint8"}, {Name: "season", Type: "uint32"}, {Name: "target", Type: "uint32"}, {Name: "choice", Type: "uint8"}}
	for _, cmd := range []uint16{H5MarketView, H5MarketOrder, H5PeakView, H5PeakAction, H5TrialView, H5TrialAction} {
		s.Recv[cmd] = reply
	}
}
