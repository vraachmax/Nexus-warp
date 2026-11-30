package main

import "testing"

func TestPhysicalDNSInventoryStable(t *testing.T) {
	first, err := physicalDNSDigest()
	if err != nil {
		t.Fatal(err)
	}
	second, err := physicalDNSDigest()
	if err != nil || len(first) != 64 || first != second {
		t.Fatal("Physical DNS inventory unavailable or changed", err)
	}
}
