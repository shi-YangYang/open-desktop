package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"spark-sharkode/Session"
)

func TestLockedDesktopStopsBeforeAccepting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &panel{account: session.NewAccount(), opening: true, trusted: true, cancel: cancel, interactive: func() error { return errors.New("locked") }}
	defer p.account.Close()
	w := httptest.NewRecorder()
	p.openHost(w, httptest.NewRequest("POST", "/devices", nil), "", true, shareOptions{}, func() (*session.Link, error) {
		t.Fatal("consumed approval while locked")
		return nil, nil
	})
	if w.Code != http.StatusConflict || p.trusted || p.opening || ctx.Err() == nil {
		t.Fatal("lock did not cancel share")
	}
	count := 0
	p.interactive = func() error {
		count++
		if count > 1 {
			return errors.New("locked")
		}
		return nil
	}
	w = httptest.NewRecorder()
	p.openHost(w, httptest.NewRequest("POST", "/devices", nil), "", true, shareOptions{}, func() (*session.Link, error) { return nil, errors.New("interrupted") })
	if w.Code != http.StatusConflict || p.opening || p.trusted {
		t.Fatal("lock during connection was ignored")
	}
}
