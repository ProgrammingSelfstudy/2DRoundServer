package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

func TestPayOfferCanOnlyHaveOneWaitingOrPaidOrder(t *testing.T) {
	st := open(t)
	place := func(no string, product int64) error {
		_, err := st.CreatePayOrder(PayOrder{OrderNo: no, RID: 1, ChargeID: product, AmountCents: 10, OfferID: -1})
		return err
	}
	if err := place("first", 301); err != nil {
		t.Fatal(err)
	}
	if err := place("second", 1705); !errors.Is(err, ErrConflict) {
		t.Fatalf("same offer with different product already waiting: %v", err)
	}
	if err := st.CancelPayOrder("first", "tester", ""); err != nil {
		t.Fatal(err)
	}
	if err := place("second", 1705); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConfirmPayOrder("second", "tester", "", 1, nil, nil); err != nil {
		t.Fatal(err)
	}
	if status, err := st.PayOfferStatus(1, -1); err != nil || status != PayDone {
		t.Fatalf("paid offer: %d, %v", status, err)
	}
	if err := place("third", 301); !errors.Is(err, ErrConflict) {
		t.Fatalf("same offer already paid: %v", err)
	}
}

func receiptFixture(t *testing.T) (*Store, *PayOrder) {
	t.Helper()
	st := open(t)
	if err := st.EnsureServer(srv("symlf_1")); err != nil {
		t.Fatal(err)
	}
	owner, err := st.CreateAccount("test", "owner", "", "")
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(owner.ID, "symlf_1", "收款回归", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	o, err := st.CreatePayOrder(PayOrder{OrderNo: "P-RECEIPT", RID: role.RID, ChargeID: 4, AmountCents: 3000})
	if err != nil {
		t.Fatal(err)
	}
	return st, o
}

func TestReceiptReplacementHistory(t *testing.T) {
	st, o := receiptFixture(t)
	for i := 0; i < 12; i++ {
		if err := st.SetPayProof(o.OrderNo, o.access, "image/png", []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
	}
	history, err := st.PayProofReplacements(o.OrderNo)
	if err != nil || len(history) != 8 {
		t.Fatalf("history count %d, err %v", len(history), err)
	}
	want := sha256.Sum256([]byte{11})
	if history[0].NewSHA256 != hex.EncodeToString(want[:]) || history[0].OldSHA256 != history[1].NewSHA256 {
		t.Fatal("receipt revision digests do not match")
	}
}

func TestOlderReceiptMigrationAndLinkExpiry(t *testing.T) {
	st, o := receiptFixture(t)
	// The pre-release migration installed the same order schema under another filename.
	if _, err := st.db.Exec(`UPDATE schema_migrations SET name='081_order_access.sql' WHERE name='083_order_access.sql'`); err != nil {
		t.Fatal(err)
	}
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.OrderAccess(o.OrderNo, o.access); err != nil {
		t.Fatal("upgrading an existing private order invalidated its live link:", err)
	}
	st.now = func() time.Time { return time.Unix(o.CreatedAt+orderAccessTTL, 0) }
	if _, err := st.OrderAccess(o.OrderNo, o.access); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired order view: %v", err)
	}
	if err := st.SetPayProof(o.OrderNo, o.access, "image/png", []byte("fixture")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired proof access: %v", err)
	}
}

func TestReceiptRequiresAnActiveRoleAndAccount(t *testing.T) {
	st, o := receiptFixture(t)
	role, err := st.RoleByID(o.RID)
	if err != nil {
		t.Fatal(err)
	}
	checkDenied := func() {
		t.Helper()
		if _, err := st.OrderAccess(o.OrderNo, o.access); !errors.Is(err, ErrNotFound) {
			t.Fatalf("order access: %v", err)
		}
		if _, err := st.RenewOrderAccess(o.OrderNo, role.AccountID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("order recovery: %v", err)
		}
		if err := st.SetPayProof(o.OrderNo, o.access, "image/png", []byte("fixture")); !errors.Is(err, ErrNotFound) {
			t.Fatalf("receipt upload: %v", err)
		}
	}
	if err := st.SetRoleStatus(role.RID, 0); err != nil {
		t.Fatal(err)
	}
	checkDenied()
	if err := st.SetRoleStatus(role.RID, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccountStatus(role.AccountID, 0, "test"); err != nil {
		t.Fatal(err)
	}
	checkDenied()
}
