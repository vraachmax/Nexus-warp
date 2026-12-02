//go:build !windows
package main
import "errors"
type routeSamples struct{IPv4,IPv6 bool}
func sampleTunRoutes()(routeSamples,error){return routeSamples{},errors.New("Windows required")}
func checkNoTunRoutes()error{return errors.New("Windows required")}

func physicalDNSDigest()(string,error){return "",errors.New("Windows required")}

func guardedUplink(string)(string,error){return "",errors.New("Windows required")}
