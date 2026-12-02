package main

import "time"

// Route sampling is local OS metadata; it sends no traffic and never changes
// the routes. It deliberately does not pretend to be a leak-proof kill switch.
const routeSampleFreshness = 35 * time.Second

func freshTunRoutes(s *tunSession, now time.Time) bool {
	return s.routeHealthy && !s.routeChecked.IsZero() && !now.Before(s.routeChecked) && now.Sub(s.routeChecked) <= routeSampleFreshness && s.routes.IPv4 && s.routes.IPv6
}
func monitorTunRoutes(s *tunSession) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
		}
		routes, e := sampleTunRoutes()
		adapter := tunAdapterUp()
		tunMu.Lock()
		if currentTun != s {
			tunMu.Unlock()
			return
		}
		s.routes = routes
		s.routeChecked = time.Now()
		s.routeHealthy = e == nil && adapter && routes.IPv4 && routes.IPv6
		if s.guarded && (!s.routeHealthy || s.guardInterrupted) {
			s.routeHealthy = false
			// Drop stale LUID permits before stopping the core. The core waiter
			// retries revocation and preserves the journal for the session owner.
			if err := runTunGuard("revoke-tun"); err != nil {
				tunNotice = "Не удалось отозвать разрешение интерфейса WFP. Выполняется остановка движка."
			}
			if err := s.cmd.Process.Kill(); err == nil {
				tunMu.Unlock()
				return
			}
			// If termination failed and the process is still alive, retry next tick
			// even if routing has since recovered: its permits may already be gone.
			s.guardInterrupted = true
		}
		tunMu.Unlock()
	}
}
