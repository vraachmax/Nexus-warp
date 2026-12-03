//go:build ignore

// This HTTP marker runs only inside the isolated CI guest.
package main

import (
	"fmt"
	"log"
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
	log.Fatal(s.ListenAndServe())
}
