package vpnhub

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var deviceLock sync.Mutex

// Use a stable random pseudonym per provider. No host hardware identifiers are read.
func deviceID(root, link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", ErrSubscription
	}
	key := sha256.Sum256([]byte(strings.ToLower(u.Host)))
	path := filepath.Join(root, "provider-devices", hex.EncodeToString(key[:]))
	deviceLock.Lock()
	defer deviceLock.Unlock()
	data, err := os.ReadFile(path)
	if err == nil && len(data) == 16 {
		return hex.EncodeToString(data), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("Не удалось прочитать идентификатор Nexus")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	data = make([]byte, 16)
	if _, err = rand.Read(data); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".device-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	// Link publishes a complete identifier without overwriting a concurrent creator.
	if err = os.Link(tmp.Name(), path); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		data, err = os.ReadFile(path)
		if err != nil || len(data) != 16 {
			return "", errors.New("Не удалось прочитать идентификатор Nexus")
		}
	}
	return hex.EncodeToString(data), nil
}
