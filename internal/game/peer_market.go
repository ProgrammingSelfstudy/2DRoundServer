package game

import (
	"encoding/json"
	"errors"
	"regexp"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

const peerMarketPageSize = 24

var peerMarketRequestID = regexp.MustCompile("^[0-9a-f]{32}$")

func sendCompetition(s *gateway.Session, cmd uint16, message string, value any) error {
	reply := proto.Message{"code": b2i(message == ""), "msg": message}
	if value != nil {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		reply["data"] = string(data)
	}
	return s.Send(cmd, reply)
}

type marketMaterial struct {
	Item      int64  `json:"item"`
	Name      string `json:"name"`
	Available int64  `json:"available"`
	Guide     int64  `json:"guidePrice"`
}

func peerMarketGood(base int64, level int) (marketGood, bool) {
	g, ok := marketCfg.byBase[base]
	item := itemTable[base]
	return g, ok && g.OpenLev <= int64(level) && item.Overlap > 1 && item.ExpireType == 0 && saleStorageMatches(base, bagBackpack, true)
}

// RegisterPeerMarket serves player listings alongside the existing gold shop.
func RegisterPeerMarket(r *gateway.Router, st *store.Store) {
	r.Handle(proto.H5MarketView, func(s *gateway.Session, req proto.Message) error {
		role := s.Role()
		if role == nil || !isH5RoleSession(s) {
			return sendCompetition(s, proto.H5MarketView, "请先登录网页角色", nil)
		}
		if err := sendAssets(s, st, role.RID); err != nil {
			return err
		}
		switch view := req.Int("view"); view {
		case 1, 2:
			var seller int64
			if view == 2 {
				seller = role.RID
			}
			list, err := st.MarketListings(role.SrvID, seller, req.Int("before"), peerMarketPageSize+1)
			if err != nil {
				return err
			}
			reply := struct {
				Listings []store.MarketListing `json:"listings"`
				Before   int64                 `json:"before"`
				Role     int64                 `json:"role"`
			}{Listings: list, Role: role.RID}
			if len(list) > peerMarketPageSize {
				reply.Listings = list[:peerMarketPageSize]
				reply.Before = list[peerMarketPageSize-1].ID
			}
			return sendCompetition(s, proto.H5MarketView, "", reply)
		case 3:
			latest, err := st.RoleByID(role.RID)
			if err != nil {
				return err
			}
			items, err := st.RoleItems(role.RID)
			if err != nil {
				return err
			}
			list := make([]marketMaterial, 0)
			for _, good := range marketCfg.Goods {
				if _, ok := peerMarketGood(good.BaseID, latest.Lev); ok && items[good.BaseID] > 0 {
					name, _ := ItemName(good.BaseID)
					list = append(list, marketMaterial{good.BaseID, name, items[good.BaseID], good.Price})
				}
			}
			return sendCompetition(s, proto.H5MarketView, "", struct {
				Materials []marketMaterial `json:"materials"`
			}{list})
		default:
			return sendCompetition(s, proto.H5MarketView, "交易行页面无效", nil)
		}
	})
	r.Handle(proto.H5MarketOrder, func(s *gateway.Session, req proto.Message) error {
		reply := func(message string, data any) error {
			return sendCompetition(s, proto.H5MarketOrder, message, data)
		}
		role := s.Role()
		if role == nil || !isH5RoleSession(s) {
			return reply("请先登录网页角色", nil)
		}
		order := store.MarketOrder{RequestID: req.Str("request_id"), Action: int(req.Int("action")),
			Subject: req.Int("subject"), Quantity: req.Int("quantity"), Price: req.Int("price")}
		if !peerMarketRequestID.MatchString(order.RequestID) || order.Action < store.MarketPost || order.Action > store.MarketCancel {
			return reply("交易请求无效", nil)
		}
		if order.Action == store.MarketPost {
			latest, err := st.RoleByID(role.RID)
			if err != nil {
				return err
			}
			if _, ok := peerMarketGood(order.Subject, latest.Lev); !ok {
				return reply("该物品暂不可寄售", nil)
			}
		}
		if order.Action == store.MarketCancel {
			order.Quantity, order.Price = 0, 0
		} else if order.Quantity < 1 || order.Quantity > store.MarketQuantityLimit || order.Price < 1 || order.Price > store.MarketPriceLimit {
			return reply("数量或单价超出范围", nil)
		}
		id, err := st.MakeMarketOrder(role.RID, role.SrvID, order)
		switch {
		case errors.Is(err, store.ErrMarketLimit):
			return reply("在售挂单已达上限", nil)
		case errors.Is(err, store.ErrMarketOwn):
			return reply("不能购买自己的挂单", nil)
		case errors.Is(err, store.ErrMarketStale):
			return reply("挂单已变化，请刷新后再试", nil)
		case errors.Is(err, store.ErrConflict):
			return reply("金币或库存不足，或订单已变更", nil)
		case err != nil:
			return err
		}
		if err := sendAssets(s, st, role.RID); err != nil {
			return err
		}
		if err := sendBackpack(s, st); err != nil {
			return err
		}
		return reply("", struct {
			ID int64 `json:"id"`
		}{id})
	})
}
