# NEXUS Windows Pro — Sandbox Pilot (OFFLINE)

**Экспериментальный тест**, не установка VPN и не готовый запуск Claude.

## Как запустить на Windows 10/11 Pro

1. Убедитесь, что в BIOS/UEFI включена виртуализация. Откройте `Win+R` → `optionalfeatures.exe` → включите **Песочница Windows / Windows Sandbox** → перезагрузитесь, если Windows попросит. Для Sandbox нужны Windows Pro (или выше), поддерживаемый процессор и достаточно памяти.
2. Скачайте архив `NEXUS-Windows-Sandbox-Pilot.zip` из GitHub Release, распакуйте в отдельную папку.
3. Посмотрите исходники PowerShell перед запуском, затем дважды нажмите `Start-NexusSandbox.cmd`.
4. В отдельном окне Windows Sandbox автоматически запустится искусственный AI/MCP-тест. Посмотрите `PASS/FAIL`; ничего в чат с паролями или приватными данными присылать не нужно.
5. Закройте Windows Sandbox. Гостевые изменения будут удалены. NEXUS ничего не меняет в Sota Connect, Amnezia, драйверах VPN, маршрутах или Windows Firewall.

Если `.cmd` не запускает Sandbox, изучите сообщение об ошибке. **Сама опция Windows Pro ещё не гарантирует, что компонент включён или что аппаратная виртуализация доступна.**

## Что демонстрируется

- **Полностью офлайн**: в `.wsb` отключены Networking, ClipboardRedirection, vGPU, PrinterRedirection, AudioInput и VideoInput; включён ProtectedClient.
- В гостевую машину смонтирован **только небольшой тестовый каталог**, и **только для чтения**. Никакие реальные документы, диски, `~\.ssh` и данные VPN не монтируются.
- Временный гостевой проект можно изменять. Пробная запись в смонтированный каталог должна завершаться отказом.
- Искусственный MCP-скрипт демонстрирует разрешённый и запрещённый путь. Фальшивый host-only marker проверяет, что непереданная папка не доступна гостю.
- Запуск с `-PrepareOnly` генерирует `.wsb`, но ничего не запускает. Именно так проверяем структуру конфигурации в GitHub Actions.

## Важные ограничения

**Никакого настоящего Claude Code, реального MCP, VPN, внешней сети или строгого Windows Sandbox E2E здесь пока нет.** CI проверяет XML и структуру пакета, а не то, что действительная система Windows Sandbox защищена от всех атак. Изолированная копия проекта и mock-allowlist тоже **не являются заменой гостевой VM**.

Если вы включите интернет для будущего Claude Code, следует отдельно проверить, через какой интерфейс и VPN проходит трафик гостя. VPN на Windows-хосте **не гарантирует VPN-маршрут внутри Sandbox**. Не включаем онлайн-режим по умолчанию.

Исходники: `scripts/windows-sandbox/` в репозитории Nexus-warp. Отчёт и текущие задачи: GitHub Issue #7.

Официальная документация Microsoft:
- https://learn.microsoft.com/en-us/windows/security/application-security/application-isolation/windows-sandbox/windows-sandbox-install
- https://learn.microsoft.com/en-us/windows/security/application-security/application-isolation/windows-sandbox/windows-sandbox-configure-using-wsb-file
