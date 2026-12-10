package game

import (
	"crypto/rand"
	"fmt"
	"time"

	"2droundserver/internal/store"
)

// pay_web is how the original server takes a top-up (capture 2026-11-05, testdata/captures/original-2026-11-05-charge): the client
// pays in 快乐币 by calling POST /api.php/pf/sygame/pay_web/?srv_id&role_id&money&name&productId on the server list's `host`; the
// server takes `money` 快乐币 (one per yuan) on the spot, delivers the product and answers with the 快乐币 left as the body. The
// real money was paid before, when the player bought 快乐币 (the panel's products 30001 to 30020, paid by QR code and confirmed in the
// admin page), so no order waits for anyone here.

// payWebMailExpire is how long the 充值返利 mail lives (the original's was 7 days: capture time_out - send_time = 604800).
const payWebMailExpire = 7 * 24 * 3600

// PayWebResult is what a pay_web payment did.
type PayWebResult struct {
	Order   *store.PayOrder
	Gold    int64 // diamonds credited at once (the tier's own)
	Extra   int64 // diamonds of the 充值返利 mail (the first-purchase or later extra); 0 = no mail
	MailID  int64
	KlbLeft int64
	Redbag  int64 // id of the red bag the payment put into the guild (products 501 to 503); 0 = none
}

// PayWebCharge pays a product with 快乐币: money is the yuan the client sent and must be the product's price. The 快乐币 products
// themselves cannot be bought this way (they are what is paid with). ErrNoKlb when the role has too few; nothing changes then.
func PayWebCharge(st *store.Store, role *store.Role, productID, money int64, now time.Time) (*PayWebResult, error) {
	return payWebTransaction(st, role, productID, money, now, "")
}

// PayWebWithTicket consumes the authorization in the same transaction as the debit.
func PayWebWithTicket(st *store.Store, role *store.Role, productID, money int64, now time.Time, ticket string) (*PayWebResult, error) {
	if ticket == "" {
		return nil, store.ErrPaymentAuthorization
	}
	return payWebTransaction(st, role, productID, money, now, ticket)
}

func payWebTransaction(st *store.Store, role *store.Role, productID, money int64, now time.Time, ticket string) (*PayWebResult, error) {
	unlock := lockChargeProduct(st, role.RID, productID)
	defer unlock()
	var result *PayWebResult
	err := st.AdminTransaction(func(tx *store.Store) error {
		if ticket != "" {
			if err := tx.ConsumePaymentTicket(ticket, role.RID, productID, money); err != nil {
				return err
			}
		}
		var err error
		result, err = payWebCharge(tx, role, productID, money, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func payWebCharge(st *store.Store, role *store.Role, productID, money int64, now time.Time) (*PayWebResult, error) {
	p, ok := chargeTable[productID]
	if !ok {
		return nil, ErrNoProduct
	}
	if !ChargeDeliverable(p) || isKlbProduct(p) || productID == oneDimeCharge || fireGiftProducts[productID] {
		return nil, ErrNotPayable
	}
	if money <= 0 || p.Cents()%100 != 0 || money != p.Cents()/100 {
		return nil, ErrPriceMoney
	}
	offerID, err := chargeOrderOffer(st, role, p, now)
	if err != nil {
		return nil, err
	}
	o, err := openChargeOrder(st, role, p, offerID, 0, "P"+rand.Text())
	if err != nil {
		return nil, err
	}
	no := o.OrderNo
	o, extra, err := confirmChargeLocked(st, no, "pay_web", fmt.Sprintf("%d 快乐币", money), money)
	if err != nil {
		return nil, err
	}
	res := &PayWebResult{Order: o, Gold: p.Gold, Extra: extra, Redbag: RedbagOfPayment(st, role, productID, now)}
	if extra > 0 {
		m, err := st.CreateMail(store.Mail{
			SrvID: role.SrvID, Type: 1, Subject: "充值返利", FromName: "", CreatedBy: "pay_web", ExpireAt: now.Unix() + payWebMailExpire,
			Content:     fmt.Sprintf("恭喜您充值成功，获得%d钻石。并且额外获得充值返利%d钻石。\n希望您在游戏中再接再厉，独占鳌头！", p.Gold, extra),
			Attachments: []store.Attachment{{Kind: store.AttachAsset, ItemID: 3, Num: extra}},
		}, []int64{role.RID})
		if err != nil {
			return nil, err
		}
		res.MailID = m.ID
	}
	ledger, err := st.RoleAssets(role.RID)
	if err != nil {
		return res, err
	}
	res.KlbLeft = klbWire(ledger)
	return res, nil
}
