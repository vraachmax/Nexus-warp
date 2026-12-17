package main

import (
	"context"
	"net/http"

	"nexus-connect/internal/vpnhub"
)

type catalogRejections struct {
	// Subset of UnsupportedSecurity for older clients. Never add to total().
	UnsupportedEncryption          int `json:"unsupportedEncryption,omitempty"`
	ParseSkipped                   int `json:"parseSkipped"`
	MalformedParameters            int `json:"malformedParameters"`
	UnprotectedSecurity            int `json:"unprotectedSecurity"`
	UnsupportedSecurity            int `json:"unsupportedSecurity"`
	IncompatibleCertificateOptions int `json:"incompatibleCertificateOptions"`
	UnsupportedTransport           int `json:"unsupportedTransport"`
	OtherRejected                  int `json:"otherRejected"`
}

func (r catalogRejections) total() int {
	return r.ParseSkipped + r.MalformedParameters + r.UnprotectedSecurity + r.UnsupportedSecurity +
		r.IncompatibleCertificateOptions + r.UnsupportedTransport + r.OtherRejected
}

type catalogDiagnostic struct {
	Format     string `json:"format"`
	Reason     string `json:"reason,omitempty"`
	Importable int    `json:"importable"`
	Skipped    int    `json:"skipped"`
	catalogRejections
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

func evaluateCatalog(candidates vpnhub.CatalogCandidates, allowGRPCMulti bool) (map[string]map[string]any, []map[string]string, catalogDiagnostic) {
	nodes, rows, rejected := catalogNodes(candidates.Lines, allowGRPCMulti)
	rejected.ParseSkipped = candidates.Skipped
	diagnostic := catalogDiagnostic{
		Format: candidates.Format, Reason: candidates.Reason,
		Importable: len(rows), Skipped: rejected.total(), catalogRejections: rejected,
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
