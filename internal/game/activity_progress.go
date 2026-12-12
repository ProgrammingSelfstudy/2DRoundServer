package game

import (
	"encoding/json"

	"2droundserver/internal/store"
)

// activityProgress remembers the exact persisted document used to price an action.
// A second session cannot use an earlier snapshot to reclaim or overwrite a reward.
type activityProgress struct {
	module   string
	previous json.RawMessage
}

func (v *activityProgress) load(db *store.Store, rid int64, state any) error {
	raw, found, err := db.RoleModule(rid, v.module)
	if err != nil || !found {
		return err
	}
	v.previous = raw
	return json.Unmarshal(raw, state)
}

func (v *activityProgress) commit(db *store.Store, rid int64, state any, change store.ModuleStateChange) error {
	next, err := json.Marshal(state)
	if err != nil {
		return err
	}
	change.RID, change.Previous, change.Next = rid, v.previous, json.RawMessage(next)
	if err := db.CommitModuleState(v.module, change); err != nil {
		return err
	}
	v.previous = next
	return nil
}
