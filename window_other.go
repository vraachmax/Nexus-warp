//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func runDesktop(url, data string) error { return launchBrowser(url) }
func showStartupError(message string)   {}

func openSubscription(uri string) error { return launchBrowser(uri) }

func bindGateway(pid int) (func(), error) { return func() {}, nil }

func protectLink(data []byte, decrypt bool) ([]byte, error) {
	return nil, errors.New("Хранилище подписки доступно в Windows")
}

func configureConsole(cmd *exec.Cmd) {}

func backgroundCommand(cmd *exec.Cmd) {}
func networkAdmin() bool              { return false }

func elevateDesktopLaunch() (bool, error) { return false, nil }
