package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"nexus-connect/internal/service"
)

func checkPipeDisconnectDuringReplacement(t *testing.T, first *tunSession, ready <-chan struct{}, cancelled <-chan error) {
	t.Helper()
	path := fmt.Sprintf("%s.test.%d", pipeName, os.Getpid())
	h, err := newControllerPipe(path, true)
	if err != nil {
		t.Fatal(err)
	}
	server := os.NewFile(uintptr(h), path)
	defer server.Close()
	previousMode := controllerServiceMode
	controllerServiceMode = true
	defer func() { controllerServiceMode = previousMode }()
	a := &api{service: &service.Service{Root: recoveryRoot}}
	serverDone := make(chan error, 1)
	go func() {
		logger := log.New(io.Discard, "", 0)
		for range 2 {
			if err := serveControllerPipeRequest(a, h, server, logger); err != nil {
				serverDone <- err
				return
			}
		}
		serverDone <- nil
	}()

	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-time.After(22 * time.Second):
		t.Fatal("replacement never reached the controlled HTTPS barrier")
	}

	status := pipeTunRequest(path, `{"action":"state"}`)
	select {
	case reply := <-status:
		if reply.Status != 200 || !pipeTunStateMatches(reply, true) {
			t.Fatalf("unexpected transitional state: %d %s", reply.Status, reply.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("state blocked the real pipe while replacement held tunMu")
	}

	disconnect := pipeTunRequest(path, `{"action":"disconnect","consent":true}`)
	select {
	case err := <-cancelled:
		if err != context.Canceled {
			t.Fatalf("real pipe did not deliver owner cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("owner disconnect did not reach the running replacement")
	}
	select {
	case reply := <-disconnect:
		if reply.Status != 200 || !pipeTunStateMatches(reply, false) {
			t.Fatalf("owner disconnect did not clean up: %d %s", reply.Status, reply.Body)
		}
	case <-time.After(35 * time.Second):
		t.Fatal("owner cleanup timed out")
	}
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serial pipe server did not finish")
	}
	if count, err := registeredGuardFilters(); err != nil || count != 0 {
		t.Fatalf("WFP after authorized release: count=%d, err=%v", count, err)
	}
}

func pipeTunStateMatches(reply controllerResponse, reconnecting bool) bool {
	var state map[string]any
	return json.Unmarshal(reply.Body, &state) == nil && state["active"] == false &&
		state["recoveryPending"] == reconnecting && (state["reconnecting"] == true) == reconnecting
}

func pipeTunRequest(path, body string) <-chan controllerResponse {
	done := make(chan controllerResponse, 1)
	go func() {
		resp, err := roundTripTunPipe(path, body)
		if err != nil {
			resp = controllerError(500, err.Error())
		}
		done <- resp
	}()
	return done
}

func roundTripTunPipe(path, body string) (controllerResponse, error) {
	return roundTripControllerTestPipe(path, controllerRequest{
		Path: "api/vpn-tun", Method: "POST", Body: json.RawMessage(body),
	})
}

func roundTripControllerTestPipe(path string, request controllerRequest) (controllerResponse, error) {
	var reply controllerResponse
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return reply, err
	}
	// Values from winnt.h, equivalent to NamedPipeClientStream Identification.
	const securitySQOSPresent = 0x00100000
	const securityIdentification = 0x00010000
	deadline := time.Now().Add(2 * time.Second)
	for {
		h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
			windows.OPEN_EXISTING, securitySQOSPresent|securityIdentification, 0)
		if errors.Is(err, windows.ERROR_PIPE_BUSY) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if err != nil {
			return reply, fmt.Errorf("open local controller pipe: %w", err)
		}
		client := os.NewFile(uintptr(h), path)
		defer client.Close()
		if err := json.NewEncoder(client).Encode(request); err != nil {
			return reply, err
		}
		err = json.NewDecoder(client).Decode(&reply)
		return reply, err
	}
}
