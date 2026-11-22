# NEXUS DNS Wire Observer 0.5.5 - Windows

Экспериментальная диагностика фактической активности классического DNS-порта 53 через встроенный Microsoft Packet Monitor (PktMon). Содержимое пакетов, домены и IP не сохраняются.

## Запуск
1. Включите Sota VPN на основной Windows, а не в Sandbox.
2. Скачайте экспериментальный ZIP из каталога downloads репозитория (NEXUS-Windows-DNS-Observer-0.5.5-preview.1.zip). GitHub Actions сейчас завершается до запуска runner, поэтому полноценного проверенного GitHub Release 0.5.5 пока нет. Скачайте ZIP и распакуйте.
3. Откройте NEXUS-DNS-Observer.cmd. По желанию введите 9 для запроса UAC и разрешите повышение системных прав.
4. В окне администратора ещё раз введите 9 для разрешения 12 секунд наблюдения.
5. Присылайте только строки OBSERVED, UNKNOWN, CLEANUP. Конфиги VPN, IP и логи не нужны.

## Ограничения
Тест включает только счётчики сетевых NIC по фильтру порта 53. Не сопоставляет физические адаптеры с VPN, не регистрирует DoH/DoT/NRPT, не доказывает отсутствие DNS/IPv6-утечки и не проверяет kill switch. Нулевые счётчики не означают «безопасно». Проверка не отключает Sota и не делает внешних запросов.

PktMon использует общесистемные фильтры: скрипт отказывается от запуска при существующих фильтрах, запрашивает права и отдельное согласие, после нормального завершения пытается остановить свой монитор и убрать временный фильтр. При аварийном прерывании может потребоваться ручная проверка через pktmon status и pktmon filter list. Никогда не удаляйте чужие фильтры.

Microsoft Learn:
https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/pktmon-start
https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/pktmon-counters
https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/pktmon-filter-add

Задача #8: https://github.com/vraachmax/Nexus-warp/issues/8

**Временный способ скачивания:** https://github.com/vraachmax/Nexus-warp/blob/main/downloads/NEXUS-Windows-DNS-Observer-0.5.5-preview.1.zip (кнопка Download raw file на GitHub). Код и ZIP загружены, архив проверен по CRC32, но ещё **не протестирован на настоящей Windows**.
