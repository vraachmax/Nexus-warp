//go:build !windows

package main

func runDesktop(url, data string) error { return launchBrowser(url) }
func showStartupError(message string)   {}
