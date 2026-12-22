package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"spark-sharkode/internal/paircode"
)

// The index contains only scoped digests of random installation credentials
// and display numbers. A number is a locator, never a registration proof.
type hostNumber struct {
	Number string    `json:"number"`
	Until  time.Time `json:"until"`
}

type hostNumbers map[string]hostNumber

func hostIndex(scope, identity string) string {
	return fmt.Sprintf("%x", digest(scope+":"+identity))
}

func (d *directory) numberPath() string {
	return filepath.Join(filepath.Dir(d.root), "host-number-windows.json")
}

func (d *directory) loadNumbers() error {
	d.numbers = make(hostNumbers)
	data, err := os.ReadFile(d.numberPath())
	if errors.Is(err, os.ErrNotExist) {
		// Preserve prior installation activations. Old records had no issue
		// time; assign a fresh pair on the first new share, never on load.
		data, err = os.ReadFile(filepath.Join(filepath.Dir(d.root), "host-numbers.json"))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		var legacy map[string]string
		if len(data) > 256<<10 || json.Unmarshal(data, &legacy) != nil || legacy == nil || len(legacy) > deviceLimit {
			return errors.New("invalid legacy host number index")
		}
		for id, number := range legacy {
			d.numbers[id] = hostNumber{Number: number}
		}
	} else if err != nil {
		return err
	} else if len(data) > 256<<10 || json.Unmarshal(data, &d.numbers) != nil || d.numbers == nil || len(d.numbers) > deviceLimit {
		return errors.New("invalid host number index")
	}
	used := make(map[string]bool, len(d.numbers))
	for id, record := range d.numbers {
		number := record.Number
		if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || !paircode.Number(number) || used[number] || record.Until.After(time.Now().Add(paircode.Window)) {
			return errors.New("invalid host number record")
		}
		used[number] = true
	}
	return nil
}

// Guarded by directory.mu. The new number becomes usable only after the
// assignment survives a restart. A client can never pick its own number.
func (d *directory) assignNumber(id string) (hostNumber, int) {
	previous, exists := d.numbers[id]
	if !exists && len(d.numbers) >= deviceLimit {
		return hostNumber{}, http.StatusTooManyRequests
	}
	used := make(map[string]bool, len(d.numbers))
	for _, v := range d.numbers {
		used[v.Number] = true
	}
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(900000000))
		if err != nil {
			return hostNumber{}, 500
		}
		number := fmt.Sprint(100000000 + n.Int64())
		if used[number] {
			continue
		}
		record := hostNumber{Number: number, Until: time.Now().UTC().Add(paircode.Window)}
		d.numbers[id] = record
		if os.MkdirAll(filepath.Dir(d.root), 0700) != nil || saveJSON(d.numberPath(), d.numbers) != nil {
			if exists {
				d.numbers[id] = previous
			} else {
				delete(d.numbers, id)
			}
			return hostNumber{}, 500
		}
		return record, 200
	}
}

// A server without enterprise login still requires an administrator to
// admit a new installation. A code is single use and never grants a session.
func (a *console) activation(w http.ResponseWriter, r *http.Request) {
	code, err := numericPassword()
	if err != nil {
		fail(w, 500, "生成激活码失败")
		return
	}
	g := a.owner
	g.mu.Lock()
	if g.login.policy.Enabled || g.accessPolicy.BoundOnly || g.draining {
		g.mu.Unlock()
		fail(w, 409, "当前接入策略不允许生成激活码")
		return
	}
	g.activation = deviceCode{digest: digest(code), until: time.Now().Add(loginWindow), left: 3}
	g.mu.Unlock()
	respond(w, map[string]string{"code": code})
}

// Called under directory.mu. Never wait for disk with gateway.mu held. The
// normal admission checks are repeated when opening the room after this call.
func (g *gateway) hostNumber(r *http.Request, identity string, login [32]byte) (record hostNumber, scope string, status int) {
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	g.mu.Lock()
	scope = g.scope()
	id := hostIndex(scope, identity)
	record = d.numbers[id]
	status = g.admission(login)
	if status == 200 && !g.login.policy.Enabled && record.Number == "" {
		// Standalone relays without an admin site use owner setup once. A
		// configured site accepts only its short-lived activation code instead.
		if r.Header.Get("Authorization") == "" {
			status = 401
		} else if g.admin == nil {
			ok := authorized(r, g.owner)
			if !g.starts.admit(time.Now(), ok) {
				status = 429
			} else if !ok {
				status = 401
			}
		} else {
			token, valid := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !valid {
				status = 401
			} else if _, ok := g.activation.consume(token, time.Now()); !ok {
				status = 401
			}
		}
	}
	g.mu.Unlock()
	if status == 200 && !time.Now().Before(record.Until) {
		record, status = d.assignNumber(id)
	}
	return
}
