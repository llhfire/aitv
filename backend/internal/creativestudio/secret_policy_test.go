package creativestudio

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAccountSecretsRequireSixRunes(t *testing.T) {
	store, _ := fixture(t)
	ctx := context.Background()
	if err := store.BootstrapAdmin(ctx, "admin@example.test", "12345"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("five-character bootstrap secret error = %v want ErrInvalid", err)
	}
	if err := store.BootstrapAdmin(ctx, "admin@example.test", "123456"); err != nil {
		t.Fatalf("six-character bootstrap secret rejected: %v", err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", "123456", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "five@example.test", "12345"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("five-character account secret error = %v want ErrInvalid", err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "six@example.test", "123456"); err != nil {
		t.Fatalf("six-character account secret rejected: %v", err)
	}
	if _, _, err = store.Login(ctx, "six@example.test", "123456", time.Hour); err != nil {
		t.Fatalf("six-character account login failed: %v", err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "unicode@example.test", "一二三四五六"); err != nil {
		t.Fatalf("six-rune unicode secret rejected: %v", err)
	}
}
