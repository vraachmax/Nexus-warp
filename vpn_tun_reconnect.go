package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const guardedReconnectDelay = 2 * time.Second
const guardedReconnectTimeout = 12 * time.Second

type guardedReconnect struct {
	node   map[string]any
	probe  func(context.Context, *tunSession) (int, error)
	uplink string
}

type tunReconnectAttempt struct {
	session *tunSession
	ctx     context.Context
	cancel  context.CancelFunc
}

// tunMu protects the queued attempt and the existing tunnel lifecycle.
var pendingTunReconnect *tunReconnectAttempt

// Published before the worker can acquire tunMu. Status reads only the
// immutable owner and cannot be delayed by probing, cleanup or the WFP bind.
var tunReconnectStatus atomic.Pointer[tunReconnectAttempt]

func reconnectStatus(owner string) map[string]any {
	attempt := tunReconnectStatus.Load()
	if attempt == nil {
		return nil
	}
	state := map[string]any{
		"active": false, "adapter": false, "verifiedRouting": false, "killSwitch": false,
		"recoveryPending": true,
	}
	if attempt.session.owner == owner {
		state["reconnecting"] = true
		state["notice"] = "Защищённое подключение восстанавливается."
	} else {
		state["occupied"] = true
		state["notice"] = "VPN занят другим авторизованным аккаунтом."
	}
	return state
}

func cancelTunReconnectLocked(owner string) {
	if attempt := pendingTunReconnect; attempt != nil && (owner == "" || owner == attempt.session.owner) {
		cancelOwnerTunReconnect(attempt.session.owner)
		pendingTunReconnect = nil
		tunReconnectStatus.CompareAndSwap(attempt, nil)
	}
}

// One identity spans queueing, startup and the final WFP bind. The handler
// takes only this mutex when recording cancellation before acquiring tunMu.
var tunReconnectControl struct {
	sync.Mutex
	attempt *tunReconnectAttempt
}

func cancelOwnerTunReconnect(owner string) {
	tunReconnectControl.Lock()
	defer tunReconnectControl.Unlock()
	if attempt := tunReconnectControl.attempt; attempt != nil && attempt.session.owner == owner {
		attempt.cancel()
	}
}

func bindReplacementTun(ctx context.Context) error {
	tunReconnectControl.Lock()
	defer tunReconnectControl.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Wait for the WFP transaction result. Killing the helper on
	// cancellation could leave its commit outcome unknown.
	if err := runTunGuard("bind"); err != nil {
		return err
	}
	tunReconnectControl.attempt = nil
	return nil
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
	ctx, cancel := context.WithCancel(context.Background())
	attempt := &tunReconnectAttempt{session: s, ctx: ctx, cancel: cancel}
	tunReconnectControl.Lock()
	tunReconnectControl.attempt = attempt
	tunReconnectControl.Unlock()
	pendingTunReconnect = attempt
	tunReconnectStatus.Store(attempt)
	recoveryNotice = reconnectScheduledNotice
	go func() {
		time.Sleep(guardedReconnectDelay)
		tunMu.Lock()
		defer tunMu.Unlock()
		startTunReconnectLocked(attempt)
	}()
}

func startTunReconnectLocked(attempt *tunReconnectAttempt) {
	defer tunReconnectStatus.CompareAndSwap(attempt, nil)
	defer func() {
		tunReconnectControl.Lock()
		defer tunReconnectControl.Unlock()
		if tunReconnectControl.attempt == attempt {
			tunReconnectControl.attempt = nil
		}
		attempt.cancel()
	}()
	if pendingTunReconnect != attempt {
		return
	}
	pendingTunReconnect = nil
	if attempt.ctx.Err() != nil {
		recoveryNotice = "Повтор отменён владельцем. Базовая блокировка WFP сохранена."
		return
	}
	ctx, cancel := context.WithTimeout(attempt.ctx, guardedReconnectTimeout)
	defer cancel()
	s := attempt.session
	err := launchTunLocked(ctx, filepath.Dir(s.dir), s.owner, s.id, s.label,
		s.reconnect.node, false, true, s.engine, s.reconnect.probe, s, false)
	if err != nil && recoveryNotice == reconnectScheduledNotice {
		recoveryNotice = "Переподключение не подтверждено. Для восстановления сети требуется отключение владельцем."
	}
}
