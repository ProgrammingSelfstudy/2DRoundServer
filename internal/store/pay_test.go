package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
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

func TestReceiptReplacementHistoryAndTokenDeviceLimit(t *testing.T) {
	st := open(t)
	a, err := st.CreateAccount("test", "owner", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var first, last string
	for i := 0; i < 17; i++ {
		last, err = st.IssueToken(a.ID, 300)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = last
		}
	}
	if _, err = st.AccountByToken(first); !errors.Is(err, ErrNotFound) {
		t.Fatal("too many device credentials")
	}
	if _, err = st.AccountByToken(last); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccountStatus(a.ID, 0, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.IssueToken(a.ID, 300); !errors.Is(err, ErrNotFound) {
		t.Fatal("disabled account received credentials")
	}
	o, err := st.CreatePayOrder(PayOrder{OrderNo: "audit-receipt", RID: 1, ChargeID: 4, AmountCents: 3000})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err = st.SetPayProof(o.OrderNo, "image/png", []byte{byte(i)}); err != nil {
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
