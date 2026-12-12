package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestEventMailDeliveryResumesAfterPartialSettlement(t *testing.T) {
	e := newMailEnv(t)
	mail := Mail{SrvID: e.a.SrvID, CreatedBy: "champion", Subject: "rank", Attachments: []Attachment{{Kind: AttachAsset, ItemID: 1, Num: 42}}}
	if err := e.s.DeliverEventMail(mail, 101, e.a.RID, "rank"); err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("interrupted settlement")
	if err := e.s.Transaction(func(tx *Store) error {
		if err := tx.DeliverEventMail(mail, 101, e.b.RID, "rank"); err != nil {
			return err
		}
		return interrupted
	}); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	for _, role := range []*Role{e.a, e.b} {
		if err := e.s.DeliverEventMail(mail, 101, role.RID, "rank"); err != nil {
			t.Fatal(err)
		}
		mails, err := e.s.MailsForRole(role)
		if err != nil || len(mails) != 1 {
			t.Fatalf("role %d mail count %d, %v", role.RID, len(mails), err)
		}
	}
	if err := e.s.DeliverEventMail(mail, 102, e.a.RID, "rank"); err != nil {
		t.Fatal(err)
	}
	if mails, err := e.s.MailsForRole(e.a); err != nil || len(mails) != 2 {
		t.Fatalf("next season: %v %v", mails, err)
	}
}

func TestModuleStatePurchaseAndWeeklyRewardRollback(t *testing.T) {
	e := newMailEnv(t)
	rid := e.a.RID
	if err := e.s.Exchange(rid, nil, nil, map[int64]int64{3: 100}, nil); err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("ranking write rejected")
	change := ModuleStateChange{RID: rid, Next: map[string]int{"Count": 3}, SpendAssets: map[int64]int64{3: 50}, GainItems: map[int64]int64{10416: 5},
		After: func(tx *Store) error {
			if _, err := tx.CreateMail(Mail{Subject: "weekly", SrvID: e.a.SrvID}, []int64{rid}); err != nil {
				return err
			}
			return rejected
		}}
	if err := e.s.CommitModuleState("trial", change); !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	if _, found, err := e.s.RoleModule(rid, "trial"); err != nil || found {
		t.Fatalf("state retained: %v, %v", found, err)
	}
	if assets, err := e.s.RoleAssets(rid); err != nil || assets[3] != 100 {
		t.Fatalf("charge retained: %v %v", assets, err)
	}
	if items, err := e.s.RoleItems(rid); err != nil || items[10416] != 0 {
		t.Fatalf("reward retained: %v %v", items, err)
	}
	if mails, err := e.s.MailsForRole(e.a); err != nil || len(mails) != 0 {
		t.Fatalf("mail retained: %v %v", mails, err)
	}
	change.After = nil
	if err := e.s.CommitModuleState("trial", change); err != nil {
		t.Fatal(err)
	}
	if err := e.s.CommitModuleState("trial", change); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if assets, err := e.s.RoleAssets(rid); err != nil || assets[3] != 50 {
		t.Fatalf("retry charge: %v %v", assets, err)
	}
	if items, err := e.s.RoleItems(rid); err != nil || items[10416] != 5 {
		t.Fatalf("retry reward: %v %v", items, err)
	}
}

func TestScopedExchangeFailureLeavesPreviousBalance(t *testing.T) {
	e := newMailEnv(t)
	rid := e.a.RID
	err := e.s.Transaction(func(tx *Store) error {
		if err := tx.Exchange(rid, nil, nil, map[int64]int64{3: 100}, nil); err != nil {
			return err
		}
		// The asset debit succeeds before the missing item is checked. The outer
		// action can still commit a refusal without losing that asset.
		if err := tx.Exchange(rid, map[int64]int64{3: 50}, map[int64]int64{77: 1}, nil, nil); !errors.Is(err, ErrConflict) {
			t.Fatalf("unaffordable exchange: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if assets, err := e.s.RoleAssets(rid); err != nil || assets[3] != 100 {
		t.Fatalf("partial charge: %v %v", assets, err)
	}
}

func TestEventSettlementAcrossConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	role := moduleRole(t, first)
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	type result struct {
		applied bool
		err     error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for _, db := range []*Store{first, second} {
		go func() {
			<-start
			applied, err := db.SettleEventOnce(role.SrvID, "test", 44, func(tx *Store) error {
				return tx.DeliverEventMail(Mail{SrvID: role.SrvID, CreatedBy: "test", Subject: "rank"}, 44, role.RID, "rank")
			})
			results <- result{applied, err}
		}()
	}
	close(start)
	count := 0
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.applied {
			count++
		}
	}
	mails, err := second.MailsForRole(role)
	if err != nil || count != 1 || len(mails) != 1 {
		t.Fatalf("applied %d, mails %d, %v", count, len(mails), err)
	}
}
