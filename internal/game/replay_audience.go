package game

import (
	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// The rows must come from the server-selected portion of a report. Some wire formats
// echo request IDs alongside them; only the explicitly selected field carries a grant.
func sendReplayReport(s *gateway.Session, st *store.Store, cmd uint16, msg proto.Message, combat int64, rows []proto.Message, field string) error {
	role := s.Role()
	if role == nil {
		return nil
	}
	var ids []int64
	for _, row := range rows {
		if id := row.Int(field); id > 0 {
			ids = append(ids, id)
		}
	}
	if err := st.GrantReplayViews(role.RID, combat, ids); err != nil {
		return err
	}
	return s.Send(cmd, msg)
}

// Championship brackets and match detail views hide the recording until the fight starts.
// Only the matches and bracket slots actually included in this response grant access.
func (c *champSvc) sendMatchReport(s *gateway.Session, cmd uint16, msg proto.Message) error {
	rows := []proto.Message{msg}
	rows = append(rows, msg.Arr("pos_list")...)
	for _, entry := range msg.Arr("list") {
		rows = append(rows, entry)
		rows = append(rows, entry.Arr("pos_list")...)
	}
	combat := int64(combatChampion)
	if c.cross {
		combat = combatCrossChampion
	}
	return sendReplayReport(s, c.st, c.id(cmd), msg, combat, rows, "replay_id")
}
