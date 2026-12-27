package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestOneHolderOfTheLockOfTheBackups(t *testing.T) {
	ctx := context.Background()
	pool, err := Connect(ctx, storetest.NewMigratedDatabase(t, Migrate))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := New(pool, Options{})
	if err != nil {
		t.Fatal(err)
	}
	release, err := s.HoldBackup(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.HoldBackup(ctx, false); !errors.Is(err, ErrBackupRunning) {
		t.Errorf("a second holder: %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := s.HoldBackup(short, true); err == nil {
		t.Error("waiting did not end with its context")
	}
	release()
	again, err := s.HoldBackup(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	again()
}
