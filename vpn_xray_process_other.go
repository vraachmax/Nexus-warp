//go:build !windows

package main
import("errors";"os/exec")
func prepareXrayProcess(*exec.Cmd){}
func signalXrayProcess(int)error{return errors.New("Windows required")}
func signalXrayConsole(int)error{return errors.New("Windows required")}
