package store

import (
	"database/sql"
	"errors"
)

const (
	MarketPost = iota + 1
	MarketBuy
	MarketCancel
)

const (
	MarketOpen = iota + 1
	MarketSold
	MarketCancelled
)

const MarketActiveLimit = 10
const MarketQuantityLimit = 999
const MarketPriceLimit = 1_000_000_000

var (
	ErrMarketLimit = errors.New("store: too many open listings")
	ErrMarketOwn   = errors.New("store: cannot buy own listing")
	ErrMarketStale = errors.New("store: listing no longer available")
)

type MarketListing struct {
	ID        int64  `json:"id"`
	Seller    int64  `json:"seller"`
	Name      string `json:"sellerName"`
	Item      int64  `json:"item"`
	Quantity  int64  `json:"quantity"`
	Remaining int64  `json:"remaining"`
	Price     int64  `json:"price"`
	Status    int    `json:"status"`
}

type MarketOrder struct {
	RequestID string
	Action    int
	Subject   int64 // item to list or listing to buy or cancel
	Quantity  int64
	Price     int64
}

func (s *Store) MarketListings(realm string, seller, before int64, limit int) ([]MarketListing, error) {
	query := `SELECT l.id,l.seller,r.name,l.item_id,l.quantity,l.remaining,l.price,l.status
		FROM peer_market_listings l JOIN roles r ON r.rid=l.seller WHERE l.srv_id=?`
	args := []any{realm}
	if seller != 0 {
		query += ` AND l.seller=?`
		args = append(args, seller)
	} else {
		query += ` AND l.status=1 AND r.status=1`
	}
	if before > 0 {
		query += ` AND l.id<?`
		args = append(args, before)
	}
	rows, err := s.db.Query(query+` ORDER BY l.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]MarketListing, 0, limit)
	for rows.Next() {
		var listing MarketListing
		if err := rows.Scan(&listing.ID, &listing.Seller, &listing.Name, &listing.Item,
			&listing.Quantity, &listing.Remaining, &listing.Price, &listing.Status); err != nil {
			return nil, err
		}
		list = append(list, listing)
	}
	return list, rows.Err()
}

// MakeMarketOrder moves escrow, payment and inventory together. A retry with the
// same terms returns the original listing ID, even if the listing has since closed.
func (s *Store) MakeMarketOrder(rid int64, realm string, order MarketOrder) (int64, error) {
	if order.Subject <= 0 || order.RequestID == "" {
		return 0, ErrConflict
	}
	if order.Action == MarketPost || order.Action == MarketBuy {
		if order.Quantity < 1 || order.Quantity > MarketQuantityLimit || order.Price < 1 || order.Price > MarketPriceLimit {
			return 0, ErrConflict
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var previous MarketOrder
	var listingID int64
	previous.RequestID = order.RequestID
	err = tx.QueryRow(`SELECT action,subject,quantity,price,listing_id FROM peer_market_requests WHERE rid=? AND request_id=?`,
		rid, order.RequestID).Scan(&previous.Action, &previous.Subject, &previous.Quantity, &previous.Price, &listingID)
	if err == nil {
		if previous != order {
			return 0, ErrConflict
		}
		return listingID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	switch order.Action {
	case MarketPost:
		listingID, err = postMarketListing(tx, rid, realm, order, s.unix())
	case MarketBuy, MarketCancel:
		listingID = order.Subject
		err = settleMarketListing(tx, rid, realm, order)
	default:
		return 0, ErrConflict
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(`INSERT INTO peer_market_requests(rid,request_id,action,subject,quantity,price,listing_id) VALUES(?,?,?,?,?,?,?)`,
		rid, order.RequestID, order.Action, order.Subject, order.Quantity, order.Price, listingID)
	if err != nil {
		return 0, err
	}
	return listingID, tx.Commit()
}

func postMarketListing(tx *sql.Tx, rid int64, realm string, order MarketOrder, now int64) (int64, error) {
	var current int
	if err := tx.QueryRow(`SELECT count(*) FROM peer_market_listings WHERE seller=? AND status=1`, rid).Scan(&current); err != nil {
		return 0, err
	}
	if current >= MarketActiveLimit {
		return 0, ErrMarketLimit
	}
	if err := spendTx(tx, rid, nil, map[int64]int64{order.Subject: order.Quantity}); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO peer_market_listings(srv_id,seller,item_id,quantity,remaining,price,status,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, realm, rid, order.Subject, order.Quantity, order.Quantity, order.Price, MarketOpen, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func settleMarketListing(tx *sql.Tx, rid int64, realm string, order MarketOrder) error {
	var listing MarketListing
	var sellerStatus int
	err := tx.QueryRow(`SELECT l.seller,l.item_id,l.remaining,l.price,r.status
		FROM peer_market_listings l JOIN roles r ON r.rid=l.seller WHERE l.id=? AND l.srv_id=? AND l.status=1`,
		order.Subject, realm).Scan(&listing.Seller, &listing.Item, &listing.Remaining, &listing.Price, &sellerStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMarketStale
	}
	if err != nil {
		return err
	}
	if order.Action == MarketCancel {
		if listing.Seller != rid {
			return ErrMarketStale
		}
		if _, err := tx.Exec(`UPDATE peer_market_listings SET status=? WHERE id=?`, MarketCancelled, order.Subject); err != nil {
			return err
		}
		return creditTx(tx, rid, nil, map[int64]int64{listing.Item: listing.Remaining})
	}
	if listing.Seller == rid {
		return ErrMarketOwn
	}
	if sellerStatus != 1 || order.Quantity > listing.Remaining || order.Price != listing.Price {
		return ErrMarketStale
	}
	status := MarketOpen
	remaining := listing.Remaining - order.Quantity
	if remaining == 0 {
		status = MarketSold
	}
	if _, err := tx.Exec(`UPDATE peer_market_listings SET status=?,remaining=? WHERE id=?`, status, remaining, order.Subject); err != nil {
		return err
	}
	total := order.Quantity * listing.Price
	if err := spendTx(tx, rid, map[int64]int64{1: total}, nil); err != nil {
		return err
	}
	if err := creditTx(tx, rid, nil, map[int64]int64{listing.Item: order.Quantity}); err != nil {
		return err
	}
	return creditTx(tx, listing.Seller, map[int64]int64{1: total}, nil)
}
