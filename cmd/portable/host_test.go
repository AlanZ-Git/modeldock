package main

import "testing"

func TestExplicitPrivateHostOnly(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "192.168.1.20", "10.2.3.4", "172.16.1.2"} {
		if e := validateHost(host); e != nil {
			t.Fatal(host, e)
		}
	}
	for _, host := range []string{"0.0.0.0", "8.8.8.8", "example.com", "::1", ""} {
		if e := validateHost(host); e == nil {
			t.Fatal("accepted unsafe host", host)
		}
	}
}
