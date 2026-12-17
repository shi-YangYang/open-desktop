package peer

import (
	"testing"
	"time"
)

func TestGatherBudget(t *testing.T) {
	// A host address alone is not evidence that NAT probing succeeded.
	ready, mapped, done := make(chan struct{}), make(chan time.Time, 2), make(chan struct{})
	result := make(chan bool, 1)
	go func() { result <- awaitCandidates(ready, mapped, done, 10*time.Millisecond, time.Second) }()
	select {
	case <-result:
		t.Fatal("no public address: left early")
	case <-time.After(35 * time.Millisecond):
	}
	mapped <- time.Now()
	mapped <- time.Now()
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("aborted usable gather")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("slow secondary server blocked offer")
	}
	close(done)
	if awaitCandidates(ready, nil, done, time.Second, time.Second) {
		t.Fatal("cancel ignored")
	}
	close(ready)
	if !awaitCandidates(ready, nil, nil, time.Second, time.Second) {
		t.Fatal("finished gather blocked")
	}
}

func TestPreparedBudget(t *testing.T) {
	mapped := make(chan time.Time, 1)
	mapped <- time.Now().Add(-time.Second)
	start := time.Now()
	if !awaitCandidates(nil, mapped, nil, 500*time.Millisecond, time.Second) || time.Since(start) > 250*time.Millisecond {
		t.Fatal("already elapsed mapped grace was charged twice")
	}
}
func TestPreparedOfferLifecycle(t *testing.T) {
	for _, discard := range []bool{false, true} {
		link, err := NewLink("", "")
		if err != nil {
			t.Fatal(err)
		}
		defer link.Close()
		if err = link.PrepareOffer(); err != nil {
			t.Fatal(err)
		}
		if err = link.PrepareOffer(); err != nil {
			t.Fatal(err)
		}
		if link.CandidateBatch() != "" || !link.updates.expires.IsZero() {
			t.Fatal("updates enabled during prepare")
		}
		if discard {
			link.Close()
		}
		link.EnableTrickle()
		before := time.Now()
		_, err = link.Offer()
		if discard {
			if err == nil || link.CandidateBatch() != "" {
				t.Fatal("closed viewer reused")
			}
			continue
		}
		if err != nil || link.CandidateBatch() == "" || link.updates.expires.Before(before.Add(18*time.Second)) {
			t.Fatal("exchange clock", err)
		}
		expires := link.updates.expires
		if _, err = link.Offer(); err == nil || !link.updates.expires.Equal(expires) {
			t.Fatal("offer replay")
		}
	}
}
