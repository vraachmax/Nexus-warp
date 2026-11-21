package service

import (
    "strconv"
    "strings"
    "time"
)

// HandshakeHealth interprets wg show IFACE latest-handshakes.
// Key exchange is not proof of internet access, DNS/IPv6 privacy or kill-switch.
func HandshakeHealth(output string, now time.Time) (string, *int64) {
    var latest int64
    for _, line := range strings.Split(output, "\n") {
        fields := strings.Fields(line)
        if len(fields) != 2 { continue }
        ts, err := strconv.ParseInt(fields[1], 10, 64)
        if err != nil || ts <= 0 || ts > now.Unix()+5 { continue }
        if ts > latest { latest = ts }
    }
    if latest == 0 { return "never", nil }
    if now.Unix()-latest > 180 { return "stale", &latest }
    return "recent", &latest
}
