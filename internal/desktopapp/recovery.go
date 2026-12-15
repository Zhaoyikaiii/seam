// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"context"
	"fmt"
	"time"

	"seam/internal/matrix"
	"seam/internal/transport"
)

// LinkRecovery describes the most recent interruption, even when the
// command panel was hidden at the instant the link stopped responding.
type LinkRecovery struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	Limit   int    `json:"limit"`
}

// Only the original dialer retries. Even if the first connection was
// manually paired by IP, reconnect to the exact certificate we accepted.
func (c *Controller) retryLink(ctx context.Context, node *matrix.Node, name, address, pin string) error {
	const attempts = 3
	if pin == "" {
		return nil
	}
	cfg, err := transport.PairingClientConfig(c.cert, c.key, pin)
	if err != nil {
		return err
	}
	active := func() bool {
		r := c.status.Recovery
		return c.outgoingCtx == ctx && ctx.Err() == nil && c.config.isTrustedFingerprint(pin) &&
			r != nil && r.Name == name && (r.State == "lost" || r.State == "retrying")
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		c.mu.Lock()
		if !active() {
			c.mu.Unlock()
			return nil
		}
		c.status.Recovery = &LinkRecovery{Name: name, State: "retrying", Attempt: attempt, Limit: attempts}
		c.record("info", fmt.Sprintf("正在重连 %s (%d/%d)", name, attempt, attempts))
		c.mu.Unlock()

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second << (attempt - 1)):
		}
		c.mu.Lock()
		if !active() {
			c.mu.Unlock()
			return nil
		}
		for _, peer := range c.discovered {
			if peer.Fingerprint == pin {
				address = peer.Address
				break
			}
		}
		c.mu.Unlock()

		accepted, needsPairing := false, false
		session, cancel := context.WithCancel(ctx)
		err = node.DialPeer(session, address, cfg, matrix.DialCallbacks{
			ExpectApproval: true,
			OnAccepted:     func(_, _, _ string) { accepted = true },
			OnWait: func(_, _, _ string) {
				needsPairing = true
				cancel()
			},
		})
		cancel()
		if accepted {
			return err
		}
		if needsPairing {
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if active() {
		c.status.Recovery = &LinkRecovery{Name: name, State: "failed"}
		c.record("error", name+" 未能重新连接，请检查网络或重新配对")
	}
	return nil
}

// DismissRecovery also stops a pending retry, but never an established link.
func (c *Controller) DismissRecovery(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.status.Recovery; r != nil && r.Name == name {
		if r.State == "retrying" && c.outgoingCancel != nil {
			c.outgoingCancel()
			c.record("info", "已取消重连 "+name)
		}
		c.status.Recovery = nil
	}
}
