package game

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"2droundserver/internal/store"
)

// charge.json: the top-up products of the client (tools/extract_charge.py).
//
//go:embed data/charge.json
var chargeJSON []byte

// ChargeProduct is a thing that can be paid for: the price is in yuan.
type ChargeProduct struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Val      float64    `json:"val"` // yuan; one product costs 0.1
	Gold     int64      `json:"gold"`
	Add      int64      `json:"add"`
	FirstAdd int64      `json:"first_add"`
	Items    [][2]int64 `json:"items"`
	VIPExp   int64      `json:"vip_exp"`
	Type     int64      `json:"type"` // 0 diamonds, 1 weekly gifts, 2 gifts and funds of the activities
	Sort     int64      `json:"sort"`
	Pic      int64      `json:"pic"`
}

// chargeAcc are the rewards of the accumulated top-up, by the sum of VIP experience paid in.
var chargeAcc = func() []struct {
	ID, Sum int64
	Items   [][2]int64
} {
	var f struct {
		Acc []struct {
			ID, Sum int64
			Items   [][2]int64
		} `json:"acc"`
	}
	if err := json.Unmarshal(chargeJSON, &f); err != nil {
		panic("game: bad charge.json")
	}
	return f.Acc
}()

var chargeTable = func() map[int64]ChargeProduct {
	var f struct {
		Products []ChargeProduct `json:"products"`
	}
	if err := json.Unmarshal(chargeJSON, &f); err != nil || len(f.Products) < 300 || len(chargeAcc) == 0 {
		panic("game: bad charge.json")
	}
	m := make(map[int64]ChargeProduct, len(f.Products))
	for _, p := range f.Products {
		m[p.ID] = p
	}
	return m
}()

// Cents is the price in cents. The 快乐币 panel's products are priced by `gold` (see klbcharge.go).
func (p ChargeProduct) Cents() int64 {
	if isKlbProduct(p) {
		return p.Gold * 100
	}
	return int64(math.Round(p.Val * 100))
}

// ChargeProductByID looks a product up.
func ChargeProductByID(id int64) (ChargeProduct, bool) {
	p, ok := chargeTable[id]
	return p, ok
}

// chargeTiers are the diamond tiers of the top-up page: the ones the original showed (capture 2026-10-21b: 6, 30, 68, 128,
// 198, 328 and 648 yuan; the 98 yuan row has no place in the page and the 25 to 518 "game top-up" rows are another channel's).
func chargeTiers() []ChargeProduct {
	var out []ChargeProduct
	for id := int64(0); id < 100; id++ {
		if p, ok := chargeTable[id]; ok && IsChargeTier(p) {
			out = append(out, p)
		}
	}
	return out
}

// IsChargeTier says whether a product is one of the diamond tiers of the top-up page.
func IsChargeTier(p ChargeProduct) bool {
	return p.ID >= 0 && p.ID < 100 && p.Type == 0 && p.Sort > 0 && strings.HasPrefix(p.Name, "普通充值")
}

// ChargeDeliverable says whether the server knows how to deliver a product.
func ChargeDeliverable(p ChargeProduct) bool {
	if IsChargeTier(p) || isOneCentProduct(p.ID) || fireGiftProducts[p.ID] {
		return true
	}
	_, ok := chargeHooks[p.ID]
	return ok
}

// ChargeHook delivers a product that is not plain diamonds (a gift, a card, a fund) after it was paid; it runs in the
// confirmation, before the order is closed, and returns what to credit besides.
type ChargeHook func(st *store.Store, role *store.Role, p ChargeProduct, bought int64) (assets, items map[int64]int64, err error)

var chargeHooks = map[int64]ChargeHook{}

// RegisterChargeHook makes a product payable and says how it is delivered.
func RegisterChargeHook(id int64, h ChargeHook) { chargeHooks[id] = h }

// chargePaidHooks run after any order was confirmed and delivered (the daily first top-up counts what was paid today).
var chargePaidHooks []func(st *store.Store, role *store.Role, p ChargeProduct) error

// chargeGuards say whether a product may be bought now (a gift limited by the cycle), asked when the order is opened.
var chargeGuards = map[int64]func(st *store.Store, role *store.Role) error{}

// RegisterChargeGuard adds a check to opening an order for a product; the error should be an ErrNotPayable.
func RegisterChargeGuard(id int64, g func(st *store.Store, role *store.Role) error) {
	chargeGuards[id] = g
}

// chargeGain is what a product pays out in diamonds and items; first says that the role never bought it before.
func chargeGain(p ChargeProduct, first bool) (assets, items map[int64]int64) {
	assets, items = map[int64]int64{}, map[int64]int64{}
	if p.Type == 0 && !isKlbProduct(p) {
		extra := p.Add
		if first {
			extra = p.FirstAdd
		}
		assets[3] = p.Gold + extra
	}
	return
}

// vipLevelFor is the VIP level a total of VIP experience reaches.
func vipLevelFor(exp int64) int {
	lev := 0
	for l := range vipExp {
		if exp >= vipExp[l] {
			lev = l
		}
	}
	return lev
}

var (
	ErrNoProduct   = errors.New("no such product")
	ErrNotPayable  = errors.New("this product cannot be paid for yet")
	ErrTooManyOpen = store.ErrPendingOrderLimit
	ErrNoKlb       = errors.New("not enough 快乐币")
	ErrPriceMoney  = errors.New("the money does not match the product")
)

// errNotPayable makes a reason that is a kind of ErrNotPayable.
func errNotPayable(why string) error { return fmt.Errorf("%w: %s", ErrNotPayable, why) }

// maxOpenOrders is how many unpaid orders a role may hold at once.
const maxOpenOrders = 5

func chargeOrderOffer(st *store.Store, role *store.Role, p ChargeProduct, now time.Time) (int64, error) {
	if role == nil || !ChargeDeliverable(p) {
		return 0, ErrNotPayable
	}
	if g, ok := chargeGuards[p.ID]; ok {
		if err := g(st, role); err != nil {
			return 0, err
		}
	}
	var offerID int64
	switch {
	case isOneCentProduct(p.ID):
		state, err := loadOneCentState(st, role.RID)
		if err != nil {
			return 0, err
		}
		if state.Bought {
			return 0, errNotPayable("bought already")
		}
		offerID = oneCentOffer
	case fireGiftProducts[p.ID]:
		active, err := activeFireGifts(st, role.RID, now)
		if err != nil {
			return 0, err
		}
		for _, window := range active {
			if fireGiftAwards[window.AwardID].ChargeID == p.ID {
				offerID = window.AwardID
				break
			}
		}
		if offerID == 0 {
			return 0, errNotPayable("no active offer")
		}
	}
	if offerID != 0 {
		_, err := st.PayOfferStatus(role.RID, offerID)
		if err == nil {
			return 0, errNotPayable("there is already an order for this offer")
		}
		if !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
	}
	return offerID, nil
}

// CreateChargeOrder opens an order for a product at the server's catalog price.
func CreateChargeOrder(st *store.Store, role *store.Role, chargeID int64, now time.Time) (*store.PayOrder, error) {
	return createChargeOrder(st, role, chargeID, now, "P"+rand.Text())
}

// CreateChargeCheckout gives only the purchasing browser a proof-upload grant.
// The database and admin views retain the public digest, never the grant.
func CreateChargeCheckout(st *store.Store, role *store.Role, chargeID int64, now time.Time) (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	grant := base64.RawURLEncoding.EncodeToString(secret[:])
	o, err := createChargeOrder(st, role, chargeID, now, proofOrderNumber(grant))
	if err != nil {
		return "", err
	}
	return "/pay/order/" + o.OrderNo + "#proof=" + grant, nil
}

func proofOrderNumber(grant string) string {
	return store.ProofOrderNumber(grant)
}

// ValidChargeProof checks the original grant's binding and lifetime. Player-facing handlers
// use Store.OrderAccess to also check current ownership and any rotated credential.
func ValidChargeProof(o *store.PayOrder, grant string, now time.Time) bool {
	return len(grant) == 43 && proofOrderNumber(grant) == o.OrderNo &&
		now.Before(time.Unix(o.CreatedAt, 0).Add(24*time.Hour))
}

func createChargeOrder(st *store.Store, role *store.Role, chargeID int64, now time.Time, no string) (*store.PayOrder, error) {
	p, ok := chargeTable[chargeID]
	if !ok {
		return nil, ErrNoProduct
	}
	offerID, err := chargeOrderOffer(st, role, p, now)
	if err != nil {
		return nil, err
	}
	return openChargeOrder(st, role, p, offerID, maxOpenOrders, no)
}

func openChargeOrder(st *store.Store, role *store.Role, p ChargeProduct, offerID int64, limit int, no string) (*store.PayOrder, error) {
	o, err := st.CreatePayOrderWithLimit(store.PayOrder{OrderNo: no, RID: role.RID, SrvID: role.SrvID, ChargeID: p.ID, AmountCents: p.Cents(), OfferID: offerID}, limit)
	if errors.Is(err, store.ErrConflict) {
		return nil, errNotPayable("there is already an order for this offer")
	}
	return o, err
}

// Acquire gameplay locks before the database transaction, in the same order as other guild operations.
func lockChargeProduct(st *store.Store, rid, product int64) func() {
	unlock := st.LockRoleCharge(rid)
	if _, isRedbag := redbagProducts[product]; !isRedbag {
		return unlock
	}
	redbagMu.Lock()
	return func() {
		redbagMu.Unlock()
		unlock()
	}
}

// ConfirmChargeOrder takes the money of an order as received: delivers the product, adds the VIP experience and raises the VIP
// level to the one the experience reaches (never lowers what the admin page set). store.ErrConflict when the order is not waiting.
func ConfirmChargeOrder(st *store.Store, no, operator, note string) (*store.PayOrder, error) {
	o, err := st.PayOrderByNo(no)
	if err != nil {
		return nil, err
	}
	unlock := lockChargeProduct(st, o.RID, o.ChargeID)
	defer unlock()
	err = st.AdminTransaction(func(tx *store.Store) error {
		var err error
		o, _, err = confirmChargeLocked(tx, no, operator, note, 0)
		return err
	})
	if err != nil {
		return nil, err
	}
	return o, nil
}

// confirmChargeLocked is ConfirmChargeOrder with the role's charge lock already held. With spendKlb > 0 the order is paid in 快乐币
// (pay_web): that many are taken in the same transaction, the diamonds are the tier's own and the first-purchase or later extra of
// the tier is not credited but returned for the 充值返利 mail.
func confirmChargeLocked(st *store.Store, no, operator, note string, spendKlb int64) (*store.PayOrder, int64, error) {
	// Another confirmation may have committed while this request waited.
	o, err := st.PayOrderByNo(no)
	if err != nil {
		return nil, 0, err
	}
	// Reject a completed/cancelled order before hooks can mutate module state.
	// This matters after an authorized reset: replaying an old paid order must
	// not reactivate a fund or increment a gift counter before the SQL conflict.
	// The store keeps its atomic status check as well; rewards/rules are unchanged.
	if o.Status != store.PayWaiting {
		return nil, 0, store.ErrConflict
	}
	p, ok := chargeTable[o.ChargeID]
	if !ok {
		return nil, 0, ErrNoProduct
	}
	role, err := st.RoleByID(o.RID)
	if err != nil {
		return nil, 0, err
	}
	rc, err := st.RoleCharge(o.RID)
	if err != nil {
		return nil, 0, err
	}
	bought := rc.Bought[fmt.Sprint(p.ID)]
	assets, items := chargeGain(p, bought == 0)
	switch {
	case isOneCentProduct(p.ID):
		state, err := loadOneCentState(st, o.RID)
		if err != nil {
			return nil, 0, err
		}
		if state.Bought {
			return nil, 0, store.ErrConflict
		}
		if o.OfferID != oneCentOffer {
			if err := st.AssignPayOffer(no, oneCentOffer); err != nil {
				return nil, 0, err
			}
		}
	case fireGiftProducts[p.ID]:
		offer, ok := fireGiftAwards[o.OfferID]
		if !ok || offer.ChargeID != p.ID {
			return nil, 0, ErrNotPayable
		}
		for _, item := range offer.Items {
			splitGains([]sellGain{{item[0], item[1]}}, 1, assets, items)
		}
	}
	var extra int64
	if spendKlb > 0 {
		ledger, err := st.RoleAssets(o.RID)
		if err != nil {
			return nil, 0, err
		}
		if ledger[klbLabel] < spendKlb {
			return nil, 0, ErrNoKlb
		}
		// the original credits the tier's diamonds and mails the extra (充值返利); the 快乐币 go in the same transaction
		if assets[3] > p.Gold {
			extra = assets[3] - p.Gold
			assets[3] = p.Gold
		}
		assets[klbLabel] -= spendKlb
	}
	if h, ok := chargeHooks[p.ID]; ok {
		a, i, err := h(st, role, p, bought)
		if err != nil {
			return nil, 0, err
		}
		for k, v := range a {
			assets[k] += v
		}
		for k, v := range i {
			items[k] += v
		}
	}
	o, err = st.ConfirmPayOrder(no, operator, note, p.VIPExp, assets, items)
	if err != nil {
		return nil, 0, err
	}
	for _, h := range chargePaidHooks {
		if err := h(st, role, p); err != nil {
			return o, extra, err
		}
	}
	if rc, err = st.RoleCharge(o.RID); err != nil {
		return nil, 0, err
	}
	if lev := vipLevelFor(rc.VIPExp); lev > role.VIPLev {
		if err := st.SetRoleVIP(o.RID, lev); err != nil {
			return nil, 0, err
		}
	}
	return o, extra, nil
}

// PayableProducts is the catalog, with diamond tiers first and other deliverable products ordered by ID.
func PayableProducts() []ChargeProduct {
	out := chargeTiers()
	var ids []int64
	for id, p := range chargeTable {
		if !IsChargeTier(p) && ChargeDeliverable(p) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if p, ok := chargeTable[id]; ok {
			out = append(out, p)
		}
	}
	return out
}
