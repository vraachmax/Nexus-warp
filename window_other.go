//go:build !windows

package main

func runDesktop(url, data string) error { return launchBrowser(url) }
func showStartupError(message string)   {}

func openSubscription(uri string) error { return launchBrowser(uri) }

func bindGateway(pid int) (func(), error) { return func() {}, nil }
