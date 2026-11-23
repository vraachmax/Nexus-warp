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
		Consent bool
	}
	if err := decode(w, r, &body); err != nil {
		fail(w, 400, err)
		return
	}
	link := strings.TrimSpace(body.Link)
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
