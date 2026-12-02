package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuardedReconnectRequiresVerifiedRevocation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		revokeErr error
		baseErr   error
	}{
		{name: "revocation failed", revokeErr: errors.New("WFP revocation failed in fixture")},
		{name: "base not confirmed", baseErr: errors.New("WFP base verification failed in fixture")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tunMu.Lock()
			defer tunMu.Unlock()
			oldRoot, oldPending, oldNotice := recoveryRoot, recoveryPending, recoveryNotice
			oldTun, oldRetry, oldTunNotice := currentTun, pendingTunReconnect, tunNotice
			defer func() {
				recoveryRoot, recoveryPending, recoveryNotice = oldRoot, oldPending, oldNotice
				currentTun, pendingTunReconnect, tunNotice = oldTun, oldRetry, oldTunNotice
			}()

			recoveryRoot = t.TempDir()
			dir := filepath.Join(catalogOwnerRoot(recoveryRoot, "owner"), "tun-123")
			if err := saveTunJournal(recoveryRoot, dir, "owner", "xray", strings.Repeat("a", 64), true); err != nil {
				t.Fatal(err)
			}
			currentTun = &tunSession{
				dir: dir, owner: "owner", engine: "xray", guarded: true,
				started: time.Now(), reconnect: &guardedReconnect{},
			}
			recoveryPending, recoveryNotice, pendingTunReconnect = false, "", nil

			revocations, checks := 0, 0
			handleTunExitLocked(currentTun, errors.New("fixture core exited"), func() error {
				revocations++
				return tc.revokeErr
			}, func() error {
				checks++
				return tc.baseErr
			})
			want, wantChecks := tc.revokeErr, 0
			if want == nil {
				want, wantChecks = tc.baseErr, 1
			}
			if revocations != 1 || checks != wantChecks {
				t.Fatalf("unexpected recovery calls: revocation=%d base checks=%d", revocations, checks)
			}
			if currentTun != nil || pendingTunReconnect != nil || !recoveryPending {
				t.Fatal("unconfirmed WFP policy permitted a replacement or lost recovery state")
			}
			if recoveryNotice != want.Error() || !strings.Contains(tunNotice, want.Error()) {
				t.Fatalf("original WFP diagnostic was lost: %q", recoveryNotice)
			}
			if j, err := readTunJournal(recoveryRoot); err != nil || !j.Guard || j.Owner != "owner" {
				t.Fatalf("protected journal was lost: %v", err)
			}
		})
	}
}
