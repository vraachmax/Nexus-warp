package main

import (
	"errors"
	"net/http"
	"nexus-connect/internal/vpnhub"
	"strings"
)

func (a *api) importSubscription(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	var body struct {
		Link    string
		Client  string
		Consent bool
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	link := strings.TrimSpace(body.Link)
	if body.Client == "happ" {
		if !body.Consent {
			fail(w, 400, errors.New("Подтвердите передачу ссылки в Happ"))
			return
		}
		normalized, e := vpnhub.NormalizeImport(link)
		if e != nil {
			fail(w, 400, e)
			return
		}
		uri := normalized
		if !vpnhub.IsHappEncrypted(uri) {
			uri = "happ://add/" + normalized
		}
		if e = openSubscription(uri); e != nil {
			fail(w, 400, errors.New("Установите Happ Desktop и включите обработку ссылок happ://"))
			return
		}
		send(w, 202, map[string]string{"message": "Ссылка передана обработчику Happ. Выберите один сервер в Happ, включите его и укажите порт SOCKS5 в NEXUS."})
		return
	}
	descriptor, err := vpnhub.InspectLink(link)
	if err != nil || descriptor.Kind != "subscription" || !body.Consent || strings.ContainsAny(link, " \"<>\\") {
		fail(w, 400, errors.New("Укажите HTTPS-ссылку и подтвердите передачу клиенту"))
		return
	}
	if err := openSubscription("hiddify://import/" + link); err != nil {
		fail(w, 400, errors.New("Установите Hiddify и зарегистрируйте его как обработчик ссылок"))
		return
	}
	send(w, 202, map[string]string{"message": "Запрошен импорт в Hiddify. Подтвердите профиль и включите подключение в клиенте."})
}
