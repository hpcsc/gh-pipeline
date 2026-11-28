package server

import (
	"net"
	"net/netip"
	"strings"
)

type addressHost string

func hostOfHeader(header string) addressHost {
	host, _, err := net.SplitHostPort(header)
	if err != nil {
		host = strings.TrimSuffix(strings.TrimPrefix(header, "["), "]")
	}
	return addressHost(host)
}

func (h addressHost) isLoopback() bool {
	if strings.EqualFold(string(h), "localhost") {
		return true
	}
	address, err := netip.ParseAddr(string(h))
	return err == nil && address.IsLoopback()
}
