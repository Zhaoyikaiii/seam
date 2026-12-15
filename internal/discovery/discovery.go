// SPDX-License-Identifier: GPL-2.0-only

// Package discovery provides zero-config LAN peer discovery over UDP multicast and broadcast.
package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	DefaultPort    = 24801
	MulticastGroup = "239.255.77.88"
	beaconMagic    = "deskflow-matrix-v1"
	announceEvery  = 1500 * time.Millisecond
	peerTTL        = 6500 * time.Millisecond
)

type Beacon struct {
	Magic       string `json:"magic"`
	Kind        string `json:"kind"` // "announce" or "probe"
	Name        string `json:"name"`
	OS          string `json:"os"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
}

type Peer struct {
	Name        string    `json:"name"`
	OS          string    `json:"os"`
	Address     string    `json:"address"`
	IP          string    `json:"ip"`
	Port        int       `json:"port"`
	Fingerprint string    `json:"fingerprint"`
	LastSeen    time.Time `json:"-"`
}

// PairCode computes a human-verifiable 6-digit code ("123-456") identical on both peers.
func PairCode(fpA, fpB string) string {
	a := strings.ToLower(strings.TrimSpace(fpA))
	b := strings.ToLower(strings.TrimSpace(fpB))
	if a > b {
		a, b = b, a
	}
	sum := sha256.Sum256([]byte(a + ":" + b))
	num := binary.BigEndian.Uint32(sum[:4]) % 1000000
	return fmt.Sprintf("%03d-%03d", num/1000, num%1000)
}

type Service struct {
	mu       sync.Mutex
	self     Beacon
	udpPort  int
	peers    map[string]Peer // keyed by Fingerprint
	onChange func([]Peer)
	probeCh  chan struct{}
}

func New(name, goos, fingerprint string, tcpPort int, onChange func([]Peer)) *Service {
	return &Service{
		self: Beacon{
			Magic:       beaconMagic,
			Kind:        "announce",
			Name:        name,
			OS:          goos,
			Port:        tcpPort,
			Fingerprint: strings.ToLower(strings.TrimSpace(fingerprint)),
		},
		udpPort:  DefaultPort,
		peers:    make(map[string]Peer),
		onChange: onChange,
		probeCh:  make(chan struct{}, 1),
	}
}

// SetSelf updates the advertised device name or listening TCP port live.
func (s *Service) SetSelf(name string, tcpPort int) {
	s.mu.Lock()
	if name != "" {
		s.self.Name = name
	}
	if tcpPort > 0 {
		s.self.Port = tcpPort
	}
	s.mu.Unlock()
	s.Probe()
}

// Probe triggers an immediate LAN discovery broadcast/probe.
func (s *Service) Probe() {
	select {
	case s.probeCh <- struct{}{}:
	default:
	}
}

// Peers returns currently live discovered LAN devices sorted by name.
func (s *Service) Peers() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	return s.snapshotLocked()
}

func (s *Service) snapshotLocked() []Peer {
	out := make([]Peer, 0, len(s.peers))
	for _, p := range s.peers {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Peer) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Address, b.Address)
	})
	return out
}

func (s *Service) pruneLocked(now time.Time) bool {
	changed := false
	for fp, p := range s.peers {
		if now.Sub(p.LastSeen) > peerTTL {
			delete(s.peers, fp)
			changed = true
		}
	}
	return changed
}

// Run listens for LAN beacons and announces this device until ctx is canceled.
func (s *Service) Run(ctx context.Context) error {
	// Open multicast listener if available, plus a standard UDP listener for broadcast packets.
	mcastAddr := &net.UDPAddr{IP: net.ParseIP(MulticastGroup), Port: s.udpPort}
	mcastConn, _ := net.ListenMulticastUDP("udp4", nil, mcastAddr)
	if mcastConn != nil {
		defer mcastConn.Close()
	}

	bcastConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: s.udpPort})
	if err != nil {
		// Fall back to ephemeral port if 24801 is already bound (e.g. second local instance).
		bcastConn, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if err != nil && mcastConn == nil {
			return err
		}
	}
	if bcastConn != nil {
		defer bcastConn.Close()
	}

	sendConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return err
	}
	defer sendConn.Close()

	stop := context.AfterFunc(ctx, func() {
		if mcastConn != nil {
			_ = mcastConn.Close()
		}
		if bcastConn != nil {
			_ = bcastConn.Close()
		}
		_ = sendConn.Close()
	})
	defer stop()

	var wg sync.WaitGroup
	readLoop := func(conn *net.UDPConn) {
		defer wg.Done()
		buf := make([]byte, 2048)
		for {
			n, addr, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			s.handlePacket(buf[:n], addr, sendConn)
		}
	}
	if mcastConn != nil {
		wg.Add(1)
		go readLoop(mcastConn)
	}
	if bcastConn != nil {
		wg.Add(1)
		go readLoop(bcastConn)
	}

	// Announce + probe immediately on start.
	s.broadcast(sendConn, "probe")
	s.broadcast(sendConn, "announce")

	ticker := time.NewTicker(announceEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return nil
		case <-s.probeCh:
			s.broadcast(sendConn, "probe")
			s.broadcast(sendConn, "announce")
		case <-ticker.C:
			s.broadcast(sendConn, "announce")
			s.mu.Lock()
			changed := s.pruneLocked(time.Now())
			var snap []Peer
			if changed && s.onChange != nil {
				snap = s.snapshotLocked()
			}
			s.mu.Unlock()
			if changed && s.onChange != nil {
				s.onChange(snap)
			}
		}
	}
}

func (s *Service) handlePacket(raw []byte, from *net.UDPAddr, sendConn *net.UDPConn) {
	if from == nil || from.IP == nil {
		return
	}
	var b Beacon
	if err := json.Unmarshal(raw, &b); err != nil {
		return
	}
	if b.Magic != beaconMagic || b.Fingerprint == "" || b.Port <= 0 || b.Port > 65535 || b.Name == "" {
		return
	}
	fp := strings.ToLower(strings.TrimSpace(b.Fingerprint))

	s.mu.Lock()
	if fp == s.self.Fingerprint {
		s.mu.Unlock()
		return
	}
	ip := from.IP.To4()
	if ip == nil {
		s.mu.Unlock()
		return
	}
	addr := fmt.Sprintf("%s:%d", ip.String(), b.Port)
	prev, existed := s.peers[fp]
	next := Peer{
		Name:        b.Name,
		OS:          b.OS,
		IP:          ip.String(),
		Port:        b.Port,
		Address:     addr,
		Fingerprint: fp,
		LastSeen:    time.Now(),
	}
	s.peers[fp] = next
	changed := !existed || prev.Name != next.Name || prev.Address != next.Address || prev.OS != next.OS
	var snap []Peer
	if changed && s.onChange != nil {
		snap = s.snapshotLocked()
	}
	s.mu.Unlock()

	if b.Kind == "probe" {
		// Reply directly via unicast so the probing peer discovers us instantly.
		s.sendUnicast(sendConn, &net.UDPAddr{IP: ip, Port: s.udpPort})
		if from.Port != s.udpPort {
			s.sendUnicast(sendConn, from)
		}
	}
	if changed && s.onChange != nil {
		s.onChange(snap)
	}
}

func (s *Service) payload(kind string) []byte {
	s.mu.Lock()
	b := s.self
	s.mu.Unlock()
	b.Kind = kind
	if b.Port <= 0 {
		return nil
	}
	data, _ := json.Marshal(b)
	return data
}

func (s *Service) sendUnicast(conn *net.UDPConn, dst *net.UDPAddr) {
	data := s.payload("announce")
	if len(data) == 0 {
		return
	}
	_, _ = conn.WriteToUDP(data, dst)
}

func (s *Service) broadcast(conn *net.UDPConn, kind string) {
	data := s.payload(kind)
	if len(data) == 0 {
		return
	}
	targets := []*net.UDPAddr{
		{IP: net.ParseIP(MulticastGroup), Port: s.udpPort},
		{IP: net.IPv4bcast, Port: s.udpPort},
	}
	// Also send to each local IPv4 interface's directed subnet broadcast address.
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagBroadcast == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 == nil || len(ipNet.Mask) != 4 {
					continue
				}
				bcast := make(net.IP, 4)
				for i := range 4 {
					bcast[i] = ip4[i] | ^ipNet.Mask[i]
				}
				targets = append(targets, &net.UDPAddr{IP: bcast, Port: s.udpPort})
			}
		}
	}
	for _, dst := range targets {
		_, _ = conn.WriteToUDP(data, dst)
	}
}
