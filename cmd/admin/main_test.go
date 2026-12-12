package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"2droundserver/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestFirstAdminRequiresOnePrivatePassword(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, invalid := range []string{"short", strings.Repeat("a", 73), "firstpass\nsecondpass"} {
		if err := initFirstAdmin(st, strings.NewReader(invalid)); err == nil {
			t.Fatal("accepted malformed password")
		}
	}
	password := strings.Repeat("A", 72)
	if err := initFirstAdmin(st, strings.NewReader(password+"\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := initFirstAdmin(st, strings.NewReader("another-password")); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("repeat init: %v", err)
	}
	admin, err := st.AdminByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if admin.Role != "superadmin" || bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)) != nil {
		t.Fatal("original administrator was changed")
	}
}
