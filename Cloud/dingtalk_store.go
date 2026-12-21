package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// The existing policy file remains the single atomic commit point. The
// separate, relay-local key is never derived from an admin password or relay PIN.
type storedLogin struct {
	loginFields
	Application []byte `json:"application,omitempty"`
}

func appCipher(file string, create bool) (cipher.AEAD, error) {
	path := filepath.Join(filepath.Dir(file), "dingtalk-app.key")
	raw, err := os.ReadFile(path)
	var key []byte
	switch {
	case create && errors.Is(err, os.ErrNotExist):
		key = make([]byte, 32)
		rand.Read(key)
		// saveJSON creates a private 0600 file in the service state directory.
		if err := saveJSON(path, key); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &key); err != nil {
			return nil, err
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func writePolicy(file string, p loginPolicy) error {
	saved := storedLogin{loginFields: loginFields{Enabled: &p.Enabled, CorpID: p.CorpID}}
	if p.app != (dingApplication{}) {
		aead, err := appCipher(file, true)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(p.app)
		if err != nil {
			return err
		}
		saved.Application = aead.Seal(nil, nil, raw, nil)
	}
	return saveJSON(file, saved)
}

func readLoginFile(file string, raw []byte) (loginPolicy, error) {
	var saved storedLogin
	if err := json.Unmarshal(raw, &saved); err != nil {
		return loginPolicy{}, err
	}
	p, err := saved.policy()
	if err != nil || len(saved.Application) == 0 {
		return p, err
	}
	aead, err := appCipher(file, false)
	if err != nil {
		return loginPolicy{}, err
	}
	plain, err := aead.Open(nil, nil, saved.Application, nil)
	if err != nil {
		return loginPolicy{}, errors.New("无法读取钉钉应用配置，请检查中转服务的本地密钥")
	}
	if err := json.Unmarshal(plain, &p.app); err != nil {
		return loginPolicy{}, err
	}
	return p, nil
}
