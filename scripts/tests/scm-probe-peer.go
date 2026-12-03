//go:build ignore

// This HTTP marker runs only inside the isolated CI guest.
package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"time"
)

var retryDNSQuestion = regexp.MustCompile(`^nx-retry-(before|during|after)-udp\x10[0-9a-f]{16}\x07invalid\x00\x00\x01\x00\x01$`)

func serveRetryDNS(conn *net.UDPConn) {
	var packet [512]byte
	for {
		n, from, err := conn.ReadFromUDP(packet[:])
		if err != nil {
			log.Fatal(err)
		}
		if n < 13 || !from.IP.Equal(net.IPv4(198, 19, 64, 1)) {
			continue
		}
		match := retryDNSQuestion.FindSubmatch(packet[13:n])
		if match == nil {
			continue
		}
		log.Printf("SCM probe peer received IPv4 UDP DNS question: %s", match[1])
		packet[2] |= 0x80 // Reply with the original ID and question and no answers.
		if _, err := conn.WriteToUDP(packet[:n], from); err != nil {
			log.Fatal(err)
		}
	}
}

func main() {
	dns, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(198, 19, 64, 2), Port: 53})
	if err != nil {
		log.Fatal(err)
	}
	go serveRetryDNS(dns)
	s := http.Server{
		Addr:              "198.19.64.2:18080",
		ReadHeaderTimeout: 2 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintln(w, "NEXUS-SCM-PROBE")
		}),
	}
	listener, err := net.Listen("tcp4", s.Addr)
	if err != nil {
		log.Fatal(err)
	}
	s.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			log.Print("SCM probe peer accepted TCP")
		}
	}
	log.Print("SCM probe peer listening")
	log.Fatal(s.Serve(listener))
}
