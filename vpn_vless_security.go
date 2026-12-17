package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	errUnsupportedCatalogEncryption   = fmt.Errorf("Параметр encryption: %w", errUnsupportedCatalogSecurity)
	errUnprotectedCatalogSecurity     = errors.New("Для VLESS требуется TLS или REALITY")
	errIncompatibleCertificateOptions = errors.New("Несовместимые параметры проверки сертификата")
)

func vlessShareSecurity(query url.Values) (mode, pin string, err error) {
	modes := query["security"]
	if len(modes) > 1 {
		return "", "", errMalformedCatalogParameters
	}
	// Normalize only the two known ASCII security tokens. Do not fold keys,
	// paths, certificates, or peer material. EqualFold alone also accepts ſ.
	raw := query.Get("security")
	switch {
	case raw == "" || raw == "none":
		return "", "", errUnprotectedCatalogSecurity
	case len(raw) == len("tls") && strings.EqualFold(raw, "tls"):
		mode = "tls"
	case len(raw) == len("reality") && strings.EqualFold(raw, "reality"):
		mode = "reality"
	default:
		return "", "", errUnsupportedCatalogSecurity
	}
	if len(query["encryption"]) > 1 {
		return "", "", errMalformedCatalogParameters
	}

	// These options have no safe representation in this share-link adapter.
	// Refuse them before a transport-specific parser can ignore them.
	for _, key := range []string{"allowInsecure", "insecure", "skip-cert-verify", "pinnedPeerCertSha256", "verifyPeerCertByName"} {
		if query.Has(key) {
			return "", "", errIncompatibleCertificateOptions
		}
	}
	if len(query["vcn"]) > 1 || query.Get("vcn") != "" ||
		mode == "tls" && (query.Get("pbk") != "" || query.Get("sid") != "") {
		return "", "", errIncompatibleCertificateOptions
	}

	pins := query["pcs"]
	// Xray share-link proposal §4.4.4 permits one empty value. TLSConfig.Build
	// omits the pin when empty, leaving the selected peer verification intact.
	if len(pins) == 0 || len(pins) == 1 && pins[0] == "" {
		return mode, "", nil
	}
	if len(pins) != 1 || mode != "tls" {
		return "", "", errIncompatibleCertificateOptions
	}
	pin, ok := normalizePeerPin(pins[0])
	if !ok {
		return "", "", errIncompatibleCertificateOptions
	}
	return mode, pin, nil
}

func normalizePeerPin(value string) (string, bool) {
	raw, err := hex.DecodeString(strings.ReplaceAll(value, ":", ""))
	if err != nil || len(raw) != sha256.Size {
		return "", false
	}
	return hex.EncodeToString(raw), true
}
