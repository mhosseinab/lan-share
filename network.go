package main

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

type endpoint struct{ Name, URL string }

type networkPolicy struct {
	hosts    map[string]bool
	localIPs map[string]bool
	networks []*net.IPNet
	links    []endpoint
	localURL string
}

func discoverNetwork(bind string, port int, base string) (networkPolicy, error) {
	p := networkPolicy{hosts: make(map[string]bool), localIPs: make(map[string]bool)}
	add := func(name, ip string, share bool) {
		host := net.JoinHostPort(ip, fmt.Sprint(port))
		p.hosts[host] = true
		p.localIPs[ip] = true
		link := (&url.URL{Scheme: "http", Host: host, Path: base}).String()
		if share {
			p.links = append(p.links, endpoint{name, link})
		} else {
			p.localURL = link
		}
	}
	if bind == "0.0.0.0" || net.ParseIP(bind).IsLoopback() {
		loopback := "127.0.0.1"
		if bind != "0.0.0.0" {
			loopback = bind
		}
		add("Local", loopback, false)
		if loopback == "127.0.0.1" {
			p.hosts[net.JoinHostPort("localhost", fmt.Sprint(port))] = true
		}
	}
	if net.ParseIP(bind).IsLoopback() {
		return p, nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return p, err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			n, ok := addr.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLoopback() || n.IP.IsUnspecified() || (bind != "0.0.0.0" && bind != n.IP.String()) {
				continue
			}
			p.networks = append(p.networks, n)
			add(iface.Name, n.IP.String(), true)
		}
	}
	sort.Slice(p.links, func(i, j int) bool {
		return p.links[i].Name < p.links[j].Name || (p.links[i].Name == p.links[j].Name && p.links[i].URL < p.links[j].URL)
	})
	if p.localURL == "" {
		if len(p.links) == 0 {
			return p, fmt.Errorf("no matching IPv4 interface for %s", bind)
		}
		p.localURL = p.links[0].URL
	}
	return p, nil
}

func peer(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

func (p networkPolicy) isLocal(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || p.localIPs[ip.String()])
}

func (p networkPolicy) allows(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, n := range p.networks {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (p networkPolicy) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		if !p.hosts[strings.ToLower(r.Host)] || !p.allows(peer(r)) {
			http.Error(w, "Access denied", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			origin := r.Header.Get("Origin")
			if (origin != "" && origin != "http://"+r.Host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("X-LAN-Share") != "1" {
				http.Error(w, "Invalid request origin or missing X-LAN-Share header", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
