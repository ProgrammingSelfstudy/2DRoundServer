package game

import (
	"errors"
	"strings"
	"testing"
	"time"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func payWebEnv(t *testing.T) (*store.Store, *store.Role) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.EnsureServer(store.Server{SrvID: "symlf_1", Name: "s1", Platform: "symlf", ZoneID: 1, Host: "127.0.0.1", Port: 8800, Status: 1, GroupID: 1}); err != nil {
		t.Fatal(err)
	}
	acc, _ := st.FindOrCreateAccount("symlf", "payweb1")
	role, err := st.CreateRole(acc.ID, "symlf_1", "直付人", 1, 1, 10401)
	if err != nil {
		t.Fatal(err)
	}
	return st, role
}

// The original's pay_web (capture 2026-11-05): `money` 快乐币 are taken at once, the tier's diamonds are credited and the
// first-purchase extra (and the later extra) arrives as a 充值返利 mail instead of diamonds.
func TestPayWebCharge(t *testing.T) {
	st, role := payWebEnv(t)
	now := time.Unix(1_800_000_000, 0)
	if err := st.Exchange(role.RID, nil, nil, map[int64]int64{klbLabel: 100}, nil); err != nil {
		t.Fatal(err)
	}

	// 30 yuan, product 4: 300 diamonds at once, 300 more by mail the first time, then 58
	res, err := PayWebCharge(st, role, 4, 30, now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Gold != 300 || res.Extra != 300 || res.KlbLeft != 70 || res.MailID == 0 {
		t.Fatalf("first 30 yuan: %+v", res)
	}
	a, _ := st.RoleAssets(role.RID)
	if a[3] != 300 || a[klbLabel] != 70 {
		t.Fatalf("assets: %v", a)
	}
	mails, err := st.MailsForRole(role)
	if err != nil || len(mails) != 1 {
		t.Fatalf("mails: %v %v", err, mails)
	}
	m := mails[0]
	if m.Subject != "充值返利" || m.ExpireAt != now.Unix()+604800 || len(m.Attachments) != 1 || m.Attachments[0].ItemID != 3 || m.Attachments[0].Num != 300 ||
		m.Content != "恭喜您充值成功，获得300钻石。并且额外获得充值返利300钻石。\n希望您在游戏中再接再厉，独占鳌头！" {
		t.Fatalf("the mail: %+v", m)
	}
	rc, _ := st.RoleCharge(role.RID)
	if rc.TotalCents != 3000 || rc.VIPExp != 300 || rc.Bought["4"] != 1 {
		t.Fatalf("totals: %+v", rc)
	}
	o, _ := st.PayOrderByNo(res.Order.OrderNo)
	if o.Status != store.PayDone || o.Operator != "pay_web" {
		t.Fatalf("order: %+v", o)
	}

	res, err = PayWebCharge(st, role, 4, 30, now)
	if err != nil || res.Gold != 300 || res.Extra != 58 || res.KlbLeft != 40 {
		t.Fatalf("second 30 yuan: %v %+v", err, res)
	}
	if m, _ := st.MailsForRole(role); len(m) != 2 || !strings.Contains(m[0].Content+m[1].Content, "充值返利58钻石") {
		t.Fatalf("the later mail: %+v", m)
	}

	// too few 快乐币: nothing changes and no order waits
	before, _ := st.RoleAssets(role.RID)
	if _, err := PayWebCharge(st, role, 20, 68, now); !errors.Is(err, ErrNoKlb) {
		t.Fatalf("68 yuan with 40: %v", err)
	}
	after, _ := st.RoleAssets(role.RID)
	if after[3] != before[3] || after[klbLabel] != before[klbLabel] {
		t.Fatalf("a refused payment changed %v to %v", before, after)
	}
	if n, _ := st.PendingPayOrders(role.RID); n != 0 {
		t.Fatalf("%d orders wait after a refusal", n)
	}

	// the money must be the product's price; the 快乐币 products cannot be paid with 快乐币; an undeliverable one is refused
	if _, err := PayWebCharge(st, role, 4, 6, now); !errors.Is(err, ErrPriceMoney) {
		t.Fatalf("wrong money: %v", err)
	}
	if _, err := PayWebCharge(st, role, 30001, 38, now); !errors.Is(err, ErrNotPayable) {
		t.Fatalf("a 快乐币 product: %v", err)
	}
	if _, err := PayWebCharge(st, role, 101, 1, now); !errors.Is(err, ErrNotPayable) && !errors.Is(err, ErrPriceMoney) {
		t.Fatalf("a product nothing delivers: %v", err)
	}
}

// A gift goes through the same payment: its guard (the daily limit) and its hook apply, and no 充值返利 mail is sent.
func TestPayWebGift(t *testing.T) {
	st, role := payWebEnv(t)
	now := time.Unix(1_800_000_000, 0)
	if err := st.Exchange(role.RID, nil, nil, map[int64]int64{klbLabel: 10}, nil); err != nil {
		t.Fatal(err)
	}
	res, err := PayWebCharge(st, role, 301, 1, now) // 每日礼包, 1 yuan (capture: 21016 then pay_web productId 301)
	if err != nil {
		t.Fatal(err)
	}
	if res.Extra != 0 || res.MailID != 0 || res.KlbLeft != 9 {
		t.Fatalf("gift: %+v", res)
	}
	if a, _ := st.RoleAssets(role.RID); a[klbLabel] != 9 {
		t.Fatalf("assets: %v", a)
	}
	if rc, _ := st.RoleCharge(role.RID); rc.Bought["301"] != 1 || rc.VIPExp != 10 {
		t.Fatalf("totals: %+v", rc)
	}
	if m, _ := st.MailsForRole(role); len(m) != 0 {
		t.Fatalf("a gift sends no mail: %+v", m)
	}
}

// The red bag products 501 to 503 (capture 2026-11-06): paid with 快乐币, the bag goes into the guild, the sender gets the reward at once.
func TestPayWebRedbag(t *testing.T) {
	st, role := payWebEnv(t)
	now := actNow
	old := chargeClock
	chargeClock = func() time.Time { return actNow }
	t.Cleanup(func() { chargeClock = old })
	if err := st.Exchange(role.RID, nil, nil, map[int64]int64{klbLabel: 1000}, nil); err != nil {
		t.Fatal(err)
	}
	// without a guild: refused with a reason, nothing taken
	_, err := PayWebCharge(st, role, 501, 12, now)
	if why, ok := PayMsg(err); !ok || why != "你还没有加入公会" || !errors.Is(err, ErrNotPayable) {
		t.Fatalf("no guild: %v", err)
	}
	if a, _ := st.RoleAssets(role.RID); a[klbLabel] != 1000 || a[3] != 0 {
		t.Fatalf("a refusal changed the assets: %v", a)
	}
	if n, _ := st.PendingPayOrders(role.RID); n != 0 {
		t.Fatalf("%d orders wait", n)
	}

	gid, err := st.CreateGuild(store.Guild{SrvID: "symlf_1", Name: "红包联盟", LeaderRID: role.RID}, 1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := PayWebCharge(st, role, 501, 12, now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Redbag == 0 || res.Extra != 0 || res.MailID != 0 || res.KlbLeft != 988 {
		t.Fatalf("12 yuan bag: %+v", res)
	}
	a, _ := st.RoleAssets(role.RID)
	if a[3] != 120 || a[10] != 550 || a[klbLabel] != 988 {
		t.Fatalf("the sender's reward (120 diamonds, 550 contribution): %v", a)
	}
	if rc, _ := st.RoleCharge(role.RID); rc.VIPExp != 120 || rc.Bought["501"] != 1 {
		t.Fatalf("totals: %+v", rc)
	}
	book, _ := loadRedbagBook(st, "symlf_1", now)
	if len(book.Bags) != 1 || book.Bags[0].ID != res.Redbag || book.Bags[0].GID != gid || book.Bags[0].Val != 600000 || book.Bags[0].Max != 10 || book.Bags[0].Kind != 1 {
		t.Fatalf("the bag: %+v", book.Bags)
	}
	if d, _ := loadRedbagDay(st, role.RID, now); d.Sent != 1 || d.Kind[1] != 1 {
		t.Fatalf("today's count: %+v", d)
	}

	// the daily number of bags a role may send (red_packet_send, 10 of any kind) stops the 11th; it is checked before the kind's own limit
	send := int(guildCfg.Const["red_packet_send"])
	for i := 1; i < send; i++ {
		if _, err := PayWebCharge(st, role, 501, 12, now); err != nil {
			t.Fatalf("bag %d: %v", i+1, err)
		}
	}
	before, _ := st.RoleAssets(role.RID)
	_, err = PayWebCharge(st, role, 501, 12, now)
	if why, ok := PayMsg(err); !ok || why != "今日发红包次数已达上限" {
		t.Fatalf("bag %d: %v", send+1, err)
	}
	if after, _ := st.RoleAssets(role.RID); after[klbLabel] != before[klbLabel] || after[3] != before[3] {
		t.Fatalf("a refused bag changed the assets: %v -> %v", before, after)
	}
}

// PushRedbagSent shows the bag to the online members: 13534 (type 1), the guild's call on channel 256 and the log line.
func TestPushRedbagSent(t *testing.T) {
	e := newEnv(t, 1000*time.Hour)
	e.setNow(actNow)
	old := chargeClock
	chargeClock = func() time.Time { return actNow }
	t.Cleanup(func() { chargeClock = old })
	a, ra := e.enter("pa", "发包人")
	b, rb := e.enter("pb", "领包人")
	gid, err := e.st.CreateGuild(store.Guild{SrvID: "symlf_1", Name: "红包联盟", LeaderRID: ra.RID}, 1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.JoinGuild(gid, rb.RID, 2, 30); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Exchange(ra.RID, nil, nil, map[int64]int64{klbLabel: 20}, nil); err != nil {
		t.Fatal(err)
	}
	role, _ := e.st.RoleByID(ra.RID)
	res, err := PayWebCharge(e.st, role, 501, 12, actNow)
	if err != nil {
		t.Fatal(err)
	}
	mail := &MailService{Store: e.st, SrvID: "symlf_1", Hub: e.gw.Hub, Now: func() time.Time { return actNow }}
	if n, err := mail.PushRedbagSent(res.Redbag); err != nil || n != 2 {
		t.Fatalf("push: %d %v", n, err)
	}
	push := b.waitFor(13534)
	if push.Int("type") != 1 || len(push.Arr("list")) != 1 || push.Arr("list")[0].Int("max_num") != 10 || push.Arr("list")[0].Int("flag") != 0 {
		t.Fatalf("13534: %v", push)
	}
	say := b.waitFor(12761)
	if say.Int("channel") != 256 || !strings.Contains(say.Str("msg"), "小清新红包") || !strings.Contains(say.Str("msg"), "href=7|") {
		t.Fatalf("12761: %v", say)
	}
	if lg := b.waitFor(13578); len(lg.Arr("guild_log_info_list")) != 1 || !strings.Contains(lg.Arr("guild_log_info_list")[0].Str("msg"), "发出了一个小清新红包") {
		t.Fatalf("13578: %v", lg)
	}
	if n := a.waitFor(13546); len(n.Arr("list")) != 1 || n.Arr("list")[0].Int("num") != 1 {
		t.Fatalf("13546: %v", n)
	}
	// the bag can be opened like one sent with the token
	id := push.Arr("list")[0].Int("id")
	b.send(13536, proto.Message{"id": id})
	if r := b.waitFor(13536); r.Int("code") != 1 || r.Int("val") < 1 {
		t.Fatalf("open: %v", r)
	}
}

func TestTicketChargeRollsBackAndRetriesOnce(t *testing.T) {
	st, role := payWebEnv(t)
	if err := st.Exchange(role.RID, nil, nil, map[int64]int64{klbLabel: 60}, nil); err != nil {
		t.Fatal(err)
	}
	ticket, err := st.IssuePaymentTicket(role.AccountID, role.RID, 4, 30)
	if err != nil {
		t.Fatal(err)
	}
	pay := func() error {
		_, err := PayWebWithTicket(st, role, 4, 30, time.Now(), ticket)
		return err
	}

	// Simulate a product entitlement failing after the order and ledger write.
	before := chargePaidHooks
	defer func() { chargePaidHooks = before }()
	refused := errors.New("entitlement unavailable")
	chargePaidHooks = append(chargePaidHooks, func(tx *store.Store, _ *store.Role, _ ChargeProduct) error {
		if err := tx.SaveState(role.RID, "settlement-test", true); err != nil {
			return err
		}
		return refused
	})
	if err := pay(); !errors.Is(err, refused) {
		t.Fatalf("settlement error: %v", err)
	}
	chargePaidHooks = before
	var delivered bool
	if found, err := st.LoadState(role.RID, "settlement-test", &delivered); err != nil || found {
		t.Fatalf("entitlement after rollback: %v %v", found, err)
	}
	if _, count, err := st.RolePayOrders(role.RID, 10, 0); err != nil || count != 0 {
		t.Fatalf("orders after rollback: %d %v", count, err)
	}
	if assets, err := st.RoleAssets(role.RID); err != nil || assets[klbLabel] != 60 || assets[3] != 0 {
		t.Fatalf("balance after rollback: %v %v", assets, err)
	}
	if err := pay(); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err := pay(); !errors.Is(err, store.ErrPaymentAuthorization) {
		t.Fatalf("second redemption: %v", err)
	}
	if assets, err := st.RoleAssets(role.RID); err != nil || assets[klbLabel] != 30 || assets[3] != 300 {
		t.Fatalf("final balance: %v %v", assets, err)
	}
	if mails, err := st.MailsForRole(role); err != nil || len(mails) != 1 {
		t.Fatalf("rebate mails: %v %v", mails, err)
	}
}

func TestPendingOrderLimitConcurrent(t *testing.T) {
	st, role := payWebEnv(t)
	const requests = 12
	results := make(chan error, requests)
	for range requests {
		go func() {
			_, err := CreateChargeOrder(st, role, 4, time.Now())
			results <- err
		}()
	}
	var opened int
	for range requests {
		if err := <-results; err == nil {
			opened++
		} else if !errors.Is(err, ErrTooManyOpen) {
			t.Fatal(err)
		}
	}
	if opened != maxOpenOrders {
		t.Fatalf("opened %d, want %d", opened, maxOpenOrders)
	}
}
