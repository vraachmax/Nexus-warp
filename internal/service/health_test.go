package service

import (
    "fmt"
    "testing"
    "time"
)

func TestHandshakeHealth(t *testing.T) {
    now := time.Unix(2_000_000_000, 0)
    cases := []struct {
        name, input, want string
        epoch int64
    }{
        {"never", "peer 0\n", "never", 0},
        {"empty", "", "never", 0},
        {"recent", fmt.Sprintf("peer %d\n", now.Unix()-90), "recent", now.Unix()-90},
        {"boundary", fmt.Sprintf("peer %d", now.Unix()-180), "recent", now.Unix()-180},
        {"stale", fmt.Sprintf("peer %d", now.Unix()-181), "stale", now.Unix()-181},
        {"future", fmt.Sprintf("peer %d", now.Unix()+200), "never", 0},
        {"malformed", "peer nonsense\npeer 0\n", "never", 0},
        {"multi-peer", fmt.Sprintf("a %d\nb %d", now.Unix()-600, now.Unix()-45), "recent", now.Unix()-45},
    }
    for _, tt := range cases {
        t.Run(tt.name, func(t *testing.T) {
            state, ts := HandshakeHealth(tt.input, now)
            if state != tt.want { t.Fatalf("got %s want %s", state, tt.want) }
            if tt.epoch == 0 && ts != nil { t.Fatalf("unexpected timestamp %d", *ts) }
            if tt.epoch != 0 && (ts == nil || *ts != tt.epoch) { t.Fatalf("wrong latest timestamp: %v", ts) }
        })
    }
}
