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
type hostNumbers map[string]string

func (d *directory) numberPath() string {
	return filepath.Join(filepath.Dir(d.root), "host-numbers.json")
}

func (d *directory) loadNumbers() error {
	d.numbers = make(hostNumbers)
	data, err := os.ReadFile(d.numberPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) > 256<<10 || json.Unmarshal(data, &d.numbers) != nil || d.numbers == nil || len(d.numbers) > deviceLimit {
		return errors.New("invalid host number index")
	}
	used := make(map[string]bool, len(d.numbers))
	for id, number := range d.numbers {
		if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || !paircode.Number(number) || used[number] {
			return errors.New("invalid host number record")
		}
		used[number] = true
	}
	return nil
}

// Guarded by directory.mu. The new number becomes usable only after the
// assignment survives a restart. A client can never pick its own number.
func (d *directory) assignNumber(id string) (string, int) {
	if len(d.numbers) >= deviceLimit {
		return "", http.StatusTooManyRequests
	}
	used := make(map[string]bool, len(d.numbers))
	for _, v := range d.numbers {
		used[v] = true
	}
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(900000000))
		if err != nil {
			return "", 500
		}
		number := fmt.Sprint(100000000 + n.Int64())
		if used[number] {
			continue
		}
		d.numbers[id] = number
		if os.MkdirAll(filepath.Dir(d.root), 0700) != nil || saveJSON(d.numberPath(), d.numbers) != nil {
			delete(d.numbers, id)
			return "", 500
		}
		return number, 200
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
func (g *gateway) hostNumber(r *http.Request, identity string, login [32]byte) (number, scope string, status int) {
	d := &g.registry
	d.mu.Lock()
	defer d.mu.Unlock()
	g.mu.Lock()
	scope = g.scope()
	id := fmt.Sprintf("%x", digest(scope+":"+identity))
	number = d.numbers[id]
	status = g.admission(login)
	if status == 200 && !g.login.policy.Enabled && number == "" {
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
	if status == 200 && number == "" {
		number, status = d.assignNumber(id)
	}
	return
}
