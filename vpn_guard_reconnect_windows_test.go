package main

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"nexus-connect/internal/service"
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
		return pendingTunReconnect != nil && pendingTunReconnect.session == first
	})
	if count() != "5" || runTunGuard("check-base") != nil {
		t.Fatal("base WFP policy missing during retry delay")
	}

	if scenario == "disconnect" {
		tunMu.Lock()
		cancelTunReconnectLocked("another-user")
		denied := pendingTunReconnect != nil && pendingTunReconnect.session == first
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

// Use the same scoped dispatcher the named pipe calls after authenticating
// its client. Hold the desktop lock to separate the cancellation signal from
// authorized policy release and inspect WFP between them.
func checkDisconnectDuringReplacement(t *testing.T, first *tunSession, ready <-chan struct{}, cancelled <-chan error) {
	t.Helper()
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-time.After(22 * time.Second):
		t.Fatal("replacement did not reach a successful controlled HTTPS probe")
	}

	checkOwnerDisconnect(t, first.owner, func() {
		select {
		case err := <-cancelled:
			if err != context.Canceled {
				t.Fatalf("owner did not cancel the running attempt: %v", err)
			}
		case <-time.After(6 * time.Second):
			t.Fatal("controller did not cancel before acquiring its cleanup lock")
		}

		tunMu.Lock()
		defer tunMu.Unlock()
		if currentTun != nil || pendingTunReconnect != nil || !recoveryPending || tunStateLocked(first.owner)["active"] != false {
			t.Fatal("cancelled attempt published a replacement session or lost recovery state")
		}
		if err := checkReconnectBase(); err != nil {
			t.Fatalf("cancelled attempt changed WFP before authorized release: %v", err)
		}
	})
}

// Drive the real exit and start handlers under tunMu. The timer and the
// engine waiter cannot advance until the controlled transition completes.
func checkDisconnectAtReplacementStart(t *testing.T, first *tunSession) {
	t.Helper()
	tunMu.Lock()
	if err := first.cmd.Process.Kill(); err != nil {
		tunMu.Unlock()
		t.Fatal(err)
	}
	select {
	case <-first.done:
	case <-time.After(8 * time.Second):
		tunMu.Unlock()
		t.Fatal("original engine did not exit")
	}
	handleTunExitLocked(first, errors.New("controlled engine exit"), revokeTunPermits, checkReconnectBase)
	attempt := pendingTunReconnect
	if attempt == nil {
		notice := recoveryNotice
		tunMu.Unlock()
		t.Fatal("replacement was not queued: " + notice)
	}

	// Keep the worker at the transition before issuing the real owner
	// request. Its early cancellation must complete while tunMu is held.
	checkOwnerDisconnect(t, first.owner, func() {
		defer tunMu.Unlock()
		select {
		case <-attempt.ctx.Done():
			if attempt.ctx.Err() != context.Canceled {
				t.Fatal(attempt.ctx.Err())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("owner cancellation was not visible at the queued-to-starting transition")
		}
		startTunReconnectLocked(attempt)
		if currentTun != nil || pendingTunReconnect != nil || !recoveryPending || tunStateLocked(first.owner)["active"] != false {
			t.Fatal("cancelled queued attempt started a replacement or lost recovery state")
		}
		if err := checkReconnectBase(); err != nil {
			t.Fatalf("base filters before owner release: %v", err)
		}
	})
}

func checkOwnerDisconnect(t *testing.T, owner string, check func()) {
	t.Helper()

	previousMode := controllerServiceMode
	controllerServiceMode = true
	defer func() { controllerServiceMode = previousMode }()
	controller := &api{service: &service.Service{Root: recoveryRoot}}
	request := controllerRequest{Path: "api/vpn-tun", Method: "POST", Body: json.RawMessage(`{"action":"disconnect","consent":true}`)}
	response := make(chan controllerResponse, 1)
	desktopLock.Lock()
	go func() { response <- controllerDispatchScoped(controller, request, owner) }()
	defer func() {
		desktopLock.Unlock()
		select {
		case reply := <-response:
			var state map[string]any
			if reply.Status != 200 || json.Unmarshal(reply.Body, &state) != nil || state["active"] != false || state["recoveryPending"] != false {
				t.Errorf("owner disconnect did not finish cleanup: %d %s", reply.Status, reply.Body)
			}
			if count, err := registeredGuardFilters(); err != nil || count != 0 {
				t.Errorf("owner disconnect left WFP filters: count=%d, err=%v", count, err)
			}
		case <-time.After(35 * time.Second):
			t.Error("owner disconnect did not complete")
		}
	}()
	check()
}
