package game

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func readCompetition[T any](t *testing.T, cl *client, cmd uint16, request proto.Message) T {
	t.Helper()
	cl.send(cmd, request)
	reply := cl.waitFor(cmd)
	if reply.Int("code") != 1 {
		t.Fatalf("%d refused: %s", cmd, reply.Str("msg"))
	}
	var result T
	if text := reply.Str("data"); text != "" {
		if err := json.Unmarshal([]byte(text), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestH5PeerMarketEscrowPartialBuyAndRetry(t *testing.T) {
	e := newEnv(t, time.Minute)
	seller, soldBy := enterH5Guild(e, "peerseller", "挂单卖家")
	buyer, boughtBy := enterH5Guild(e, "peerbuyer", "挂单买家")
	const item, price = 10152, 157
	if err := e.st.SetRoleLevel(soldBy.RID, 55); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Exchange(soldBy.RID, nil, nil, nil, map[int64]int64{item: 3}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Exchange(boughtBy.RID, nil, nil, map[int64]int64{1: 500}, nil); err != nil {
		t.Fatal(err)
	}
	sellerBefore, _ := e.st.RoleAssets(soldBy.RID)
	buyerBefore, _ := e.st.RoleAssets(boughtBy.RID)
	type view struct {
		Listings  []store.MarketListing
		Materials []marketMaterial
	}
	type ack struct{ ID int64 }
	materials := readCompetition[view](t, seller, proto.H5MarketView, proto.Message{"view": 3})
	if len(materials.Materials) != 1 || materials.Materials[0].Item != item {
		t.Fatalf("inventory returned to seller: %+v", materials)
	}
	post := proto.Message{"action": store.MarketPost, "subject": item, "quantity": 3, "price": price, "request_id": strings.Repeat("a", 32)}
	id := readCompetition[ack](t, seller, proto.H5MarketOrder, post).ID
	if again := readCompetition[ack](t, seller, proto.H5MarketOrder, post).ID; id == 0 || id != again {
		t.Fatalf("posting retry: id=%d, retry=%d", id, again)
	}
	book := readCompetition[view](t, buyer, proto.H5MarketView, proto.Message{"view": 1})
	if len(book.Listings) != 1 || book.Listings[0].Remaining != 3 {
		t.Fatalf("book: %+v", book)
	}
	buy := proto.Message{"action": store.MarketBuy, "subject": id, "quantity": 1, "price": price, "request_id": strings.Repeat("b", 32)}
	readCompetition[ack](t, buyer, proto.H5MarketOrder, buy)
	readCompetition[ack](t, buyer, proto.H5MarketOrder, buy)
	readCompetition[ack](t, seller, proto.H5MarketOrder,
		proto.Message{"action": store.MarketCancel, "subject": id, "request_id": strings.Repeat("c", 32)})
	if book = readCompetition[view](t, buyer, proto.H5MarketView, proto.Message{"view": 1}); len(book.Listings) != 0 {
		t.Fatalf("cancelled listing still in book: %+v", book)
	}
	sellerItems, _ := e.st.RoleItems(soldBy.RID)
	buyerItems, _ := e.st.RoleItems(boughtBy.RID)
	sellerAfter, _ := e.st.RoleAssets(soldBy.RID)
	buyerAfter, _ := e.st.RoleAssets(boughtBy.RID)
	if sellerItems[item] != 2 || buyerItems[item] != 1 ||
		sellerAfter[1] != sellerBefore[1]+price || buyerAfter[1] != buyerBefore[1]-price {
		t.Fatalf("items: %v/%v; coins: %v/%v", sellerItems, buyerItems, sellerAfter, buyerAfter)
	}
}

func TestH5PeakMatchFeedsAdvancedTrialsAndSeasonReward(t *testing.T) {
	e := newEnv(t, time.Minute)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, dayZone)
	e.setNow(now)
	first, a := enterH5Guild(e, "peakatk", "参赛甲")
	second, b := enterH5Guild(e, "peakdef", "参赛乙")
	for _, r := range []*store.Role{a, b} {
		if err := e.st.SetRoleLevel(r.RID, 55); err != nil {
			t.Fatal(err)
		}
	}
	season := readCompetition[peakView](t, first, proto.H5PeakView, proto.Message{}).Season
	join := proto.Message{"action": 1, "season": season}
	readCompetition[struct{}](t, first, proto.H5PeakAction, join)
	readCompetition[struct{}](t, second, proto.H5PeakAction, join)
	challenge := proto.Message{"action": 2, "season": season, "opponent": b.RID}
	match := readCompetition[store.PeakMatch](t, first, proto.H5PeakAction, challenge)
	retry := readCompetition[store.PeakMatch](t, first, proto.H5PeakAction, challenge)
	if match.Replay <= 0 || retry != match || (match.Winner != a.RID && match.Winner != b.RID) {
		t.Fatalf("match %v, retry %v", match, retry)
	}
	played := readCompetition[peakView](t, first, proto.H5PeakView, proto.Message{})
	if len(played.Standings) != 2 || played.Standings[0].Score != 3 || played.Standings[1].Score != 1 || played.Own.Matches != 1 {
		t.Fatalf("after match: %+v", played)
	}
	first.send(25810, proto.Message{})
	list := first.waitFor(25810)
	for _, task := range list.Arr("feat_list") {
		if task.Int("id") == 42200 && task.Int("finish") != questDone {
			t.Fatalf("peak appearance trial: %v", task)
		}
	}
	first.send(25812, proto.Message{"id": 42200})
	if reply := first.waitFor(25812); reply.Int("code") != 1 || reply.Int("finish_time") != now.Unix() {
		t.Fatalf("trial claim: %v", reply)
	}
	first.send(25812, proto.Message{"id": 42200})
	if reply := first.waitFor(25812); reply.Int("code") != 0 {
		t.Fatalf("duplicate trial reward: %v", reply)
	}
	e.advance(7 * 24 * time.Hour)
	winner, winnerRole := first, a
	if match.Winner == b.RID {
		winner, winnerRole = second, b
	}
	ended := readCompetition[peakView](t, winner, proto.H5PeakView, proto.Message{})
	if ended.Season == season || len(ended.Rewards) != 1 || ended.Rewards[0].Rank != 1 {
		t.Fatalf("rollover and rewards: %+v", ended)
	}
	before, _ := e.st.RoleAssets(winnerRole.RID)
	order := proto.Message{"action": 3, "season": season}
	readCompetition[store.PeakReward](t, winner, proto.H5PeakAction, order)
	readCompetition[store.PeakReward](t, winner, proto.H5PeakAction, order)
	after, _ := e.st.RoleAssets(winnerRole.RID)
	if after[1]-before[1] != ended.Rewards[0].Gold {
		t.Fatalf("season reward duplicated: %v -> %v", before, after)
	}
}
