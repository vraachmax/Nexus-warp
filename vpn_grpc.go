package main

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"unicode"
)

const grpcMultiMode = "multi"

// Xray's share-link specification defines omitted mode as gun and multi as
// the pinned core's explicit multiMode. The other modes are not aliases.
func grpcNodeOptions(link *url.URL, query url.Values) (map[string]string, error) {
	for name, values := range query {
		if len(values) != 1 {
			return nil, errMalformedCatalogParameters
		}
		switch name {
		case "type", "security", "serviceName", "mode", "sni", "fp", "pcs", "pbk", "sid", "flow", "alpn", "encryption", "udp":
		case "authority":
			if values[0] != "" {
				return nil, errUnsupportedCatalogTransport
			}
		default:
			return nil, errUnsupportedCatalogTransport
		}
	}
	service := query.Get("serviceName")
	if strings.TrimSpace(service) == "" || strings.IndexFunc(service, unicode.IsControl) >= 0 {
		return nil, errMalformedCatalogParameters
	}
	options := map[string]string{"grpc-service-name": service}
	mode := query.Get("mode")
	switch mode {
	case "":
		if query.Has("mode") {
			return nil, errMalformedCatalogParameters
		}
	case "gun":
	case grpcMultiMode:
		if link.Scheme != "vless" || query.Get("udp") == "false" || query.Get("flow") != "" {
			return nil, errUnsupportedCatalogTransport
		}
		if _, hasPassword := link.User.Password(); hasPassword || !validXrayGRPCMultiID(link.User.Username()) {
			return nil, errMalformedCatalogParameters
		}
		if query.Get("security") == "reality" {
			key, keyErr := base64.RawURLEncoding.DecodeString(query.Get("pbk"))
			shortID := query.Get("sid")
			if _, shortErr := hex.DecodeString(shortID); keyErr != nil || len(key) != 32 || len(shortID) > 16 || shortErr != nil {
				return nil, errMalformedCatalogParameters
			}
		}
		options["grpc-mode"] = grpcMultiMode
	default:
		return nil, errUnsupportedCatalogTransport
	}
	return options, nil
}

func validXrayGRPCMultiID(id string) bool {
	// Xray accepts both UUIDs and nonempty custom IDs of up to 30 bytes.
	if strings.TrimSpace(id) == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 {
		return false
	}
	if len(id) <= 30 {
		return true
	}
	if len(id) == 36 && id[8] == '-' && id[13] == '-' && id[18] == '-' && id[23] == '-' {
		id = strings.ReplaceAll(id, "-", "")
	}
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func usesGRPCMulti(node map[string]any) bool {
	options, _ := node["grpc-opts"].(map[string]string)
	return options["grpc-mode"] == grpcMultiMode
}
