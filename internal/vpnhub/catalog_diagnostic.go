package vpnhub

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

var (
	ErrCatalogBodyLimit = fmt.Errorf("превышен размер подписки: %w", ErrSubscription)
	ErrCatalogRowLimit  = fmt.Errorf("превышено число записей подписки: %w", ErrSubscription)
)

// CatalogCandidates uses the same adapters as import. Lines stay inside the
// controller; only the fixed categories and counts may enter diagnostics.
type CatalogCandidates struct {
	Lines   []string
	Format  string
	Reason  string
	Skipped int
}

func ParseCatalogBody(body string) (CatalogCandidates, error) {
	result := CatalogCandidates{Format: "unknown"}
	if len(body) > maxSubscription {
		result.Reason = "body-limit"
		return result, ErrCatalogBodyLimit
	}
	decoded, err := decodeSubscriptionBody(body)
	switch {
	case err != nil:
		if http.DetectContentType([]byte(strings.TrimSpace(body))) == "text/html; charset=utf-8" {
			result.Format, result.Reason = "html", "html"
		} else {
			result.Reason = "unrecognized-encoding"
		}
		return result, err
	case decoded == "":
		result.Reason = "empty"
		return result, ErrSubscription
	case clashCandidate(decoded):
		result.Format = "clash-yaml"
		result.Lines, result.Skipped, err = ClashLinks(decoded)
	case strings.HasPrefix(decoded, "{") || strings.HasPrefix(decoded, "["):
		result.Format = "structured-json"
		result.Lines, result.Skipped, err = StructuredLinks(decoded)
	default:
		result.Lines, result.Skipped, err = parseLineSubscription(decoded)
		if strings.Contains(decoded, "://") {
			result.Format = "share-links"
		}
	}
	if err == nil {
		return result, nil
	}
	switch {
	case errors.Is(err, ErrCatalogRowLimit):
		result.Reason = "row-limit"
	case http.DetectContentType([]byte(decoded)) == "text/html; charset=utf-8":
		result.Format, result.Reason, result.Skipped = "html", "html", 0
	case result.Format == "unknown":
		result.Reason, result.Skipped = "unrecognized-content", 0
	case result.Format == "structured-json" && !json.Valid([]byte(decoded)):
		result.Reason = "malformed-json"
	case result.Format == "clash-yaml" && result.Skipped == 0:
		result.Reason = "invalid-clash"
	default:
		result.Reason = "no-valid-servers"
	}
	return result, err
}
