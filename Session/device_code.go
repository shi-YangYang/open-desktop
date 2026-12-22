package session

import (
	"errors"
	"spark-sharkode/internal/paircode"
)

func deviceCodeValid(code string) bool {
	if len(code) != 8 {
		return false
	}
	for _, b := range code {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

// DisconnectDevice invalidates only this binding's window. A normal Link.Close
// ends the current session without asking the device to verify again.
func (a *Account) DisconnectDevice(id string) error {
	a.clearApproval(id)
	d, err := a.directory()
	if err != nil {
		return err
	}
	v, err := d.lookup(id)
	if err != nil {
		return err
	}
	return enroll(d.ctx, d.endpoint, "disconnect", v.Token, d.token, map[string]string{"id": id}, nil)
}

func (a *Account) DeviceCode(id string) (string, error) {
	d, err := a.directory()
	if err != nil {
		return "", err
	}
	v, err := d.lookup(id)
	if err != nil || v.Role != "host" || !a.desktopReady() {
		return "", noDevice
	}
	var result struct{ Code string }
	err = enroll(d.ctx, d.endpoint, "device-code", v.Token, d.token, map[string]string{"id": id}, &result)
	if err != nil {
		return "", err
	}
	if !deviceCodeValid(result.Code) {
		return "", invalidResponse
	}
	return result.Code, nil
}

func (a *Account) RequestDeviceWithCode(id string, code string) (*DeviceCall, error) {
	if code != "" && !paircode.Password(code) {
		return nil, errors.New("请输入连接密码或 8 位设备验证码")
	}
	call, err := a.RequestDevice(id)
	if err != nil {
		return nil, err
	}
	call.code = code
	return call, nil
}
