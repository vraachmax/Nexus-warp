//go:build ignore

// This HTTP marker runs only inside the isolated CI guest.
package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

func main() {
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
