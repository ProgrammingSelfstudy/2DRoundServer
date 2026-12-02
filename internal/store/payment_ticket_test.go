package store

import (
	"errors"
	"testing"
	"time"
)

func TestPaymentTicketBindsOwnerRoleProductPriceAndExpiry(t *testing.T) {
	e := newMailEnv(t)
	if _, err := e.s.IssuePaymentTicket(e.b.AccountID, e.a.RID, 4, 30); !errors.Is(err, ErrPaymentAuthorization) {
		t.Fatalf("other account: %v", err)
	}
	ticket, err := e.s.IssuePaymentTicket(e.a.AccountID, e.a.RID, 4, 30)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][3]int64{{e.b.RID, 4, 30}, {e.a.RID, 3, 30}, {e.a.RID, 4, 60}} {
		if err := e.s.ConsumePaymentTicket(ticket, want[0], want[1], want[2]); !errors.Is(err, ErrPaymentAuthorization) {
			t.Fatalf("mismatched payment fields %v: %v", want, err)
		}
	}
	e.advance(2 * time.Minute)
	if err := e.s.ConsumePaymentTicket(ticket, e.a.RID, 4, 30); !errors.Is(err, ErrPaymentAuthorization) {
		t.Fatalf("expired ticket: %v", err)
	}
}
