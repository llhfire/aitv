package creativestudio

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPricesRequireAdminAndExplicitSetup(t *testing.T) {
	store, _ := fixture(t)
	ctx := context.Background()
	secret := "fixture-admin-login-2026"
	if err := store.BootstrapAdmin(ctx, "admin@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, admin, err := store.Login(ctx, "admin@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateAccount(ctx, admin.ID, "user@example.test", secret); err != nil {
		t.Fatal(err)
	}
	_, user, err := store.Login(ctx, "user@example.test", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.StagePrice(ctx, "video_generate"); err == nil {
		t.Fatal("missing price treated as free")
	}
	if err = store.SaveStagePrice(ctx, user.ID, "video_generate", 10); !errors.Is(err, ErrForbidden) {
		t.Fatal("user set price")
	}
	if err = store.SaveStagePrice(ctx, admin.ID, "video_generate", -1); !errors.Is(err, ErrInvalid) {
		t.Fatal("negative price accepted")
	}
	if err = store.SaveStagePrice(ctx, admin.ID, "video_generate", 10); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveStagePrice(ctx, admin.ID, "local_compose", 0); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveStagePrice(ctx, admin.ID, "voice_transcribe", 3); err != nil {
		t.Fatalf("save voice_transcribe price: %v", err)
	}
	if n, err := store.StagePrice(ctx, "voice_transcribe"); err != nil || n != 3 {
		t.Fatalf("voice_transcribe price missing: %d %v", n, err)
	}
	if n, err := store.StagePrice(ctx, "video_generate"); err != nil || n != 10 {
		t.Fatal("price missing")
	}
	if n, err := store.StagePrice(ctx, "local_compose"); err != nil || n != 0 {
		t.Fatal("explicit zero price missing")
	}
	if _, err = store.ListStagePrices(ctx, user.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("user read admin pricing")
	}
	prices, err := store.ListStagePrices(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundTranscribe := false
	for _, row := range prices {
		if row.Stage == "voice_transcribe" && row.Label == "语音转写" && row.Amount == 3 && row.Configured {
			foundTranscribe = true
		}
	}
	if !foundTranscribe {
		t.Fatalf("voice_transcribe price summary missing: %#v", prices)
	}
}
