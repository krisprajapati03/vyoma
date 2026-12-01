package main

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// originAllowed says whether a browser page may talk to the agent.
// Any https site (the POS is hosted on https) and localhost on any port (development) are allowed.
// The agent only listens on this computer, so this is about stopping other web pages, not other computers.
func originAllowed(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Hostname()
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1")
}

// target is where a print job goes.
type target struct {
	Kind string // "tcp" or "spooler"
	Addr string // host:port for tcp, printer name for spooler
}

// parseTarget reads the "printer" field: "tcp://192.168.1.50:9100" (port optional, default 9100)
// or the name of a printer installed in Windows.
func parseTarget(s string) (target, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return target{}, errors.New("choose a printer")
	}
	if strings.HasPrefix(strings.ToLower(s), "tcp://") {
		host := s[len("tcp://"):]
		if host == "" || strings.ContainsAny(host, "/ ?#") {
			return target{}, errors.New("network printer address looks wrong, use tcp://192.168.1.50:9100")
		}
		if _, _, err := net.SplitHostPort(host); err != nil {
			host = net.JoinHostPort(strings.Trim(host, "[]"), "9100")
		}
		return target{Kind: "tcp", Addr: host}, nil
	}
	if len(s) > 200 {
		return target{}, errors.New("printer name is too long")
	}
	return target{Kind: "spooler", Addr: s}, nil
}
