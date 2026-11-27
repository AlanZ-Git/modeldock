package main

import (
	"fmt"
	"net"
)

func validateHost(host string) error {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || !(ip.IsLoopback() || ip.IsPrivate()) {
		return fmt.Errorf("host must be an explicit loopback/private IPv4 address, not wildcard/public/DNS")
	}
	return nil
}
