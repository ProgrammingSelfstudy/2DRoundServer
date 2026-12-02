package game

import (
	"container/list"
	"strconv"
	"testing"
)

func TestTrainingCacheTouchesAndEvicts(t *testing.T) {
	c := snapshotCache{items: make(map[string]*list.Element)}
	for i := 0; i < maxTrainingSnapshots; i++ {
		k := strconv.Itoa(i)
		c.put(k, []byte(k))
	}
	c.get("0")
	c.put("1", []byte("1"))
	c.put("new", []byte("new"))
	if _, ok := c.get("2"); ok {
		t.Fatal("oldest snapshot retained")
	}
	for _, key := range []string{"1", "0", "new"} {
		if raw, ok := c.get(key); !ok || string(raw) != key {
			t.Fatalf("lost snapshot %q", key)
		}
	}
	if len(c.items) != maxTrainingSnapshots || c.recency.Len() != maxTrainingSnapshots {
		t.Fatal("cache grew beyond capacity")
	}
}
