package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func checkGuardedReconnect(t *testing.T, first *tunSession, scenario, guard string) {
	t.Helper()
	if first.reconnect == nil {
		t.Fatal("original endpoint uplink was not recorded")
	}
	if runTunGuard("check-base") == nil {
		t.Fatal("base verification accepted active TUN permits")
	}
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	wait := func(timeout time.Duration, condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for !condition() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", scenario)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	count := func() string {
		t.Helper()
		out, err := exec.Command(guard, "status").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	wait(time.Second*6, func() bool {
		tunMu.Lock()
		defer tunMu.Unlock()
		return pendingTunReconnect == first
	})
	if count() != "5" || runTunGuard("check-base") != nil {
		t.Fatal("base WFP policy missing during retry delay")
	}

	if scenario == "disconnect" {
		tunMu.Lock()
		cancelTunReconnectLocked("another-user")
		denied := pendingTunReconnect == first
		cancelTunReconnectLocked(first.owner)
		recoverTunFor(recoveryRoot, first.owner)
		tunMu.Unlock()
		if !denied {
			t.Fatal("another user cancelled the retry")
		}
		time.Sleep(guardedReconnectDelay + 250*time.Millisecond)
		tunMu.Lock()
		defer tunMu.Unlock()
		if currentTun != nil || pendingTunReconnect != nil || recoveryPending || count() != "0" {
			t.Fatal("owner disconnect did not cancel retry and release guard")
		}
		return
	}

	var replacement *tunSession
	wait(45*time.Second, func() bool {
		tunMu.Lock()
		defer tunMu.Unlock()
		replacement = currentTun
		return pendingTunReconnect == nil
	})
	if scenario == "success" {
		tunMu.Lock()
		ready := replacement != nil && replacement != first && replacement.owner == first.owner &&
			replacement.id == first.id && replacement.engine == first.engine && replacement.guarded &&
			replacement.reconnect == nil && tunStateLocked(first.owner)["active"] == true
		tunMu.Unlock()
		if !ready || count() != "7" {
			t.Fatal("one-shot guarded replacement was not verified")
		}
		if err := replacement.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		wait(15*time.Second, func() bool {
			tunMu.Lock()
			defer tunMu.Unlock()
			return currentTun == nil
		})
	} else if replacement != nil {
		t.Fatal("unavailable HTTPS origin produced an active session")
	}
	time.Sleep(guardedReconnectDelay + 250*time.Millisecond)
	tunMu.Lock()
	defer tunMu.Unlock()
	if currentTun != nil || pendingTunReconnect != nil || !recoveryPending || count() != "5" {
		t.Fatal("retry budget did not end in a blocked state")
	}
}
