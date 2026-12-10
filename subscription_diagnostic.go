package main

import (
	"context"
	"net/http"

	"nexus-connect/internal/vpnhub"
)

type catalogDiagnostic struct {
	Format               string `json:"format"`
	Reason               string `json:"reason,omitempty"`
	Importable           int    `json:"importable"`
	Skipped              int    `json:"skipped"`
	UnsupportedTransport int    `json:"unsupportedTransport"`
}

type catalogContentError struct{ diagnostic catalogDiagnostic }

func (*catalogContentError) Error() string {
	return "Подписка пуста или не содержит поддерживаемых серверов"
}

func subscriptionCandidates(ctx context.Context, root, link string, deviceID bool) (vpnhub.CatalogCandidates, error) {
	descriptor, err := vpnhub.InspectLink(link)
	if err != nil {
		return vpnhub.CatalogCandidates{}, err
	}
	if descriptor.Kind == "subscription" {
		if deviceID {
			ctx, err = vpnhub.WithDeviceRegistration(ctx, root, link)
			if err != nil {
				return vpnhub.CatalogCandidates{}, err
			}
		}
		return vpnhub.FetchCatalogCandidates(ctx, link)
	}
	return vpnhub.CatalogCandidates{Format: "share-links", Lines: []string{link}}, nil
}

func evaluateCatalog(candidates vpnhub.CatalogCandidates) (map[string]map[string]any, []map[string]string, catalogDiagnostic) {
	nodes, rows, rejected, unsupported := catalogNodes(candidates.Lines)
	diagnostic := catalogDiagnostic{
		Format: candidates.Format, Reason: candidates.Reason,
		Importable: len(rows), Skipped: rejected + candidates.Skipped,
		UnsupportedTransport: unsupported,
	}
	if diagnostic.Reason == "" && len(rows) == 0 {
		diagnostic.Reason = "no-valid-servers"
	}
	return nodes, rows, diagnostic
}

func writeCatalogDiagnostic(w http.ResponseWriter, diagnostic catalogDiagnostic) {
	message := "Ответ подписки не содержит пригодных серверов"
	switch diagnostic.Reason {
	case "empty":
		message = "Получен пустой ответ"
	case "html":
		message = "Получена HTML-страница вместо подписки"
	case "malformed-json":
		message = "JSON ответа повреждён"
	case "invalid-clash":
		message = "Не удалось разобрать структуру Clash/Mihomo"
	case "unrecognized-encoding", "unrecognized-content":
		message = "Не удалось распознать содержимое подписки"
	case "body-limit", "row-limit":
		message = "Ответ подписки превышает допустимый размер или число записей"
	}
	send(w, 400, map[string]any{"code": "catalog-content", "error": message, "diagnostic": diagnostic})
}
