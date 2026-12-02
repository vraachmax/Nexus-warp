package main

import (
	"context"
	"path/filepath"
	"time"
)

const guardedReconnectDelay = 2 * time.Second
const guardedReconnectTimeout = 12 * time.Second

type guardedReconnect struct {
	node   map[string]any
	probe  func(context.Context, *tunSession) (int, error)
	uplink string
}

// tunMu protects the scheduled retry, currentTun and the recovery journal.
// Only the live service process has the approved node and a retry budget.
var pendingTunReconnect *tunSession

func cancelTunReconnectLocked(owner string) {
	if pendingTunReconnect != nil && (owner == "" || owner == pendingTunReconnect.owner) {
		pendingTunReconnect = nil
	}
}

func scheduleTunReconnectLocked(s *tunSession) {
	pendingTunReconnect = s
	recoveryNotice = "Защищённое подключение прервано. Ожидается одна попытка переподключения."
	go func() {
		time.Sleep(guardedReconnectDelay)
		tunMu.Lock()
		defer tunMu.Unlock()
		if pendingTunReconnect != s {
			return
		}
		pendingTunReconnect = nil
		ctx, cancel := context.WithTimeout(context.Background(), guardedReconnectTimeout)
		defer cancel()
		err := launchTunLocked(ctx, filepath.Dir(s.dir), s.owner, s.id, s.label,
			s.reconnect.node, false, true, s.engine, s.reconnect.probe, s, false)
		if err != nil {
			recoveryNotice = "Переподключение не подтверждено. Для восстановления сети требуется отключение владельцем."
		}
	}()
}
