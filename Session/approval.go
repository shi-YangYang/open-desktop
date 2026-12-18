package session

import (
	"context"
	"errors"
	"time"
)

type approval struct {
	proof string
	until time.Time
}

func (a *Account) approvalFor(id string) approval {
	a.mu.Lock()
	defer a.mu.Unlock()
	arm := a.arms[id]
	if time.Now().Before(arm.until) {
		return arm
	}
	delete(a.arms, id)
	return approval{}
}
func (a *Account) clearApproval(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.arms, id)
}

// ClearApprovals is used on a local stop, logout or application exit. Nothing
// in the persistent vault, including the binding key, can recreate these proofs.
func (a *Account) ClearApprovals() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.arms = nil
}

func (a *Account) AuthorizeDevice(id string, hours int) error {
	if hours != 0 && hours != 1 && hours != 8 && hours != 24 {
		return errors.New("请选择 1、8 或 24 小时")
	}
	d, err := a.directory()
	if err != nil {
		return err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "host" {
		return noDevice
	}
	a.clearApproval(id)
	arm := approval{randomDeviceToken(), time.Now().Add(time.Duration(hours) * time.Hour)}
	err = enroll(d.ctx, d.endpoint, "arm", v.Token, d.token, map[string]any{"id": id, "hours": hours, "token": arm.proof}, nil)
	if err != nil || hours == 0 {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if d.ctx.Err() != nil {
		return loginRequired
	}
	if a.arms == nil {
		a.arms = map[string]approval{}
	}
	a.arms[id] = arm
	return nil
}

// Both the local monotonic deadline and the relay's shorter session cap must
// hold. Expiry closes an active direct path too, even if the relay is down.
func (a *Account) OpenAuthorized(id, request string) (*Link, error) {
	d, err := a.directory()
	if err != nil {
		return nil, err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "host" {
		return nil, noDevice
	}
	arm := a.approvalFor(id)
	if arm.proof == "" {
		return nil, noDevice
	}
	var g grant
	err = enroll(d.ctx, d.endpoint, "automatic", v.Token, d.token, map[string]string{"id": id, "request": request, "token": arm.proof}, &g)
	if err != nil {
		return nil, err
	}
	l, err := d.join(v, g, request, false)
	if err != nil {
		return nil, err
	}
	if a.approvalFor(id) != arm {
		l.Close()
		return nil, noDevice
	}
	expiry := time.AfterFunc(time.Until(arm.until), l.Close)
	context.AfterFunc(l.ctx, func() { expiry.Stop() })
	return l, nil
}
