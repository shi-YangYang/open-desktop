package main

import (
	"sort"
	"time"
)

type sessionSummary struct {
	ID         string    `json:"id"`
	State      string    `json:"state"`
	Reconnects int       `json:"reconnects,omitempty"`
	Created    time.Time `json:"created"`
	Expires    time.Time `json:"expires"`
	ToViewer   uint64    `json:"toViewer"`
	ToHost     uint64    `json:"toHost"`
}

func (g *gateway) sessionSnapshot() (rows []sessionSummary, toViewer, toHost uint64) {
	g.mu.Lock()
	rows = make([]sessionSummary, 0, len(g.devices))
	for _, p := range g.devices {
		state := "waiting"
		switch {
		case p.room != nil && p.room.peers[0] != nil && p.room.peers[1] != nil:
			state = "connected"
		case p.joins > 0:
			state = "reconnecting"
		case p.viewer != [32]byte{}:
			state = "paired"
		}
		rows = append(rows, sessionSummary{
			ID: p.id, State: state, Reconnects: max(0, p.joins-1),
			Created: p.created, Expires: p.deadline(),
			ToViewer: p.toViewer.Load(), ToHost: p.toHost.Load(),
		})
	}
	g.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].Created.After(rows[j].Created) })
	return rows, g.toViewer.Load(), g.toHost.Load()
}

func (g *gateway) endSession(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.devices[id]
	if p == nil {
		return false
	}
	g.remove(p)
	return true
}
