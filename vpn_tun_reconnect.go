package main

import (
	"context"
	"errors"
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

func checkReconnectBase() error {
	if err := runTunGuard("check-base"); err != nil {
		return errors.New("Базовые фильтры WFP или отсутствие разрешений TUN не подтверждены.")
	}
	return nil
}

func handleTunExitLocked(s *tunSession, exitErr error, revoke, checkBase func() error) {
	if currentTun != s {
		return
	}
	currentTun = nil
	revoked := recoverTunWithRevoke(recoveryRoot, "", revoke)
	if s.guardInterrupted {
		recoveryNotice = "Проверка системного маршрута или адаптера не пройдена. " + recoveryNotice
	}
	if revoked && s.guarded && s.engine == "xray" && exitErr != nil &&
		!s.started.IsZero() && !s.guardInterrupted && s.reconnect != nil {
		if err := checkBase(); err != nil {
			recoveryNotice = err.Error()
		} else {
			scheduleTunReconnectLocked(s)
		}
	}
	tunNotice = "Движок остановился. " + recoveryNotice
	if !s.guarded {
		tunNotice += " Обычная сеть может быть доступна."
	}
}

const reconnectScheduledNotice = "Защищённое подключение прервано. Ожидается одна попытка переподключения."

func scheduleTunReconnectLocked(s *tunSession) {
	pendingTunReconnect = s
	recoveryNotice = reconnectScheduledNotice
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
		if err != nil && recoveryNotice == reconnectScheduledNotice {
			recoveryNotice = "Переподключение не подтверждено. Для восстановления сети требуется отключение владельцем."
		}
	}()
}
