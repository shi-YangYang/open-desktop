package peer

import (
	"testing"
	"time"
)

func TestReadyPoll(t *testing.T) {
	p := &Link{opened: make(chan struct{}), done: make(chan struct{})}
	if p.Ready(0) || p.Ready(-1) || p.Ready(1) {
		t.Fatal("a pending channel was reported ready")
	}
	close(p.opened)
	misses := 0
	for i := 0; i < 10000; i++ {
		if !p.Ready(0) {
			misses++
		}
	}
	t.Logf("ready poll misses=%d/10000", misses)
	if misses != 0 {
		t.Error("immediate timer raced an already established channel")
	}
	if allocs := testing.AllocsPerRun(1000, func() { _ = p.Ready(1) }); allocs != 0 {
		t.Errorf("already ready: %g allocations", allocs)
	}
	close(p.done)
	if p.Ready(0) || p.Ready(1) || p.Ready(5000) {
		t.Fatal("closed channel became ready")
	}
}

func TestReadyWake(t *testing.T) {
	for _, connected := range []bool{true, false} {
		p := &Link{opened: make(chan struct{}), done: make(chan struct{})}
		result := make(chan bool, 1)
		go func() { result <- p.Ready(5000) }()
		time.Sleep(time.Millisecond)
		if connected {
			close(p.opened)
		} else {
			close(p.done)
		}
		select {
		case ok := <-result:
			if ok != connected {
				t.Fatal("wrong wait result")
			}
		case <-time.After(time.Second):
			t.Fatal("wait did not end")
		}
	}
}
