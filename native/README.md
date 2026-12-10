# NEXUS Desktop: native Windows migration (draft)

This is the first native WPF client for the current Go controller. It opens no browser or WebView2. It starts its own headless controller on loopback and uses the existing authenticated API. The old release remains unchanged. The local HTTP API is a transitional interface, not the intended privileged service boundary.

Build on Windows with .NET 8 SDK:
`dotnet publish native/Nexus.Desktop.csproj -c Release -r win-x64 --self-contained true -o out/native`

Place the publish output alongside the existing NEXUS-Connect.exe, mihomo.exe, NexusSetup.iso and their notices. Launch NEXUS-Desktop.exe. The preview requests UAC at startup; production should use an unprivileged GUI plus a separately authorized service. Do not distribute as a verified security product.

Current actions: import/list subscription nodes, restore saved node selection when the provider still returns it, check Windows, enable Hyper-V with explicit consent, select licensed Windows installation media, launch and stop the existing gateway/VM. A restart may be necessary; no automatic reboot. Guest apps and full Internet are not verified by gateway readiness.

## Release gates

- Native client build and launch on clean Windows 11 Pro/Enterprise with virtualization enabled; clear unsupported edition/firmware errors.
- Provisioning job survives reboot; save server preference before reboot without leaking credentials. Official licensed OS media and explicit app install consent. Guest provisioning reports actual app installation, login readiness, and network test separately.
- Replace loopback HTTP with authenticated local IPC and a Windows service; GUI close must not unexpectedly terminate networking. Explicit shutdown, recovery and rollback.
- Verify no direct-route fallback from guest when upstream unavailable, DNS/IPv6 policy, host reboot, stale node and process crash. No status claims based solely on a running process.
- Design server list, subscription overview, tray, latency measurements, connection diagnostics, workspace launcher and settings as separate native views. Avoid representing unmeasured latency or unverified locations.
- Reproducible clean installer, dependency verification, code signing, and VM lifecycle tests. Do not replace existing release until tested.

## 0.6 preview packaging
Separate native-only host launcher, self-contained .NET 8 runtime and existing controller/guest media. CI produces a ZIP and NSIS installer named NEXUS-Native, without replacing the legacy package. Portable entry point: native/NEXUS-Desktop.exe. The guest browser still uses WebView2, not the host WPF shell. Installer does not install WireGuard automatically; WireGuard profile operations require the official Windows client to be installed separately. Uninstall removes installed program files, not user VM/profile data; stop networking before uninstalling. No code signing or clean-machine install verification yet.

VPN Hub and AI Space are distinct native views. HTTPS preview/listing is shared, but the system VPN page currently activates WireGuard profiles only. TUN for subscription nodes, independent privileged service, and complete setup automation are outstanding.

### Installed service migration
The current native build requires Setup.exe. The WPF GUI connects to the SCM-managed NEXUS service via an administrator-only named pipe instead of launching the local HTTP controller. The service uses its own profile and does not automatically migrate the old user data. No standard-user authorization yet: UAC remains required. The ZIP by itself is not a ready-to-run package. The installer smoke job checks service registration, IPC and removal, not actual VPN traffic or VM connectivity.

## Native UI refresh
The default UI now permits browsing and input before elevation. The first controller operation requests a UAC session; navigation alone does not. The application displays an honest interface state and separate HTTPS catalog and WireGuard controls. Build captures actual WPF visual trees as PNGs during Windows smoke tests. A push to the dedicated v2 branch publishes an unsigned prerelease to GitHub Releases only after all native CI gates pass. This is not a production release or evidence of real subscription compatibility.

## Approved reference design
The native screens implement the cyan graphite two-column reference with a traced vector version of the supplied NEXUS brand (white wordmark for dark surfaces), gradients, a power control and layered workspace illustration. UI captures remain actual WPF renders. Server names, state, and counts are sourced from the controller; unavailable metrics, subscription plan, installed app checks, and leak protection are not fabricated. AI server selection opens the shared catalog on demand. The current reference is a visual target, not proof of exact pixel equality or of features scheduled for 0.7–1.0.

## Reference fidelity pass
The entire design uses a 1536×960 logical WPF canvas fitted uniformly to the available client area rather than shrinking columns independently. Actual native screenshots are captured at canonical resolution and at the fitted window size. At compact sizes controls scale proportionally, with no fabricated server rows or connection stats. Settings use a wider right column. Remaining unsupported product features are not simulated as live controls.

## Reference detail pass
The WPF design now includes native frameless window controls, a uniform 1536×960 design surface, separate radial hero and card gradients, traced decorative app glyphs from the approved reference (not official brand asset files), compact settings and collapsed advanced setup controls. An installed-app capture emits card geometry as JSON in addition to screenshots at both sizes. The empty-state and unverified labels remain intentionally different from the reference's fictional active account, servers and successful security metrics. No screenshot is used as a fake UI background.

### Reference geometry pass
Compared the installed WPF captures from e28062e to all three approved design images at matched aspect ratio. Previous AI Space overflow was 33 logical px. This revision reduces hero/preflight padding, aligns card bottoms, replaces triangular decorations with smooth low-opacity curves, and adds provider-label-derived flags and a dense reference-style server row without fabricated pings. Display flags are not proof of actual exit location. Actual feature/connection status remains different from the illustrative active-account reference. Visual equality requires inspecting new installed screenshots; no claim of pixel identity is made from source alone.

The installed smoke test now rejects default layout overflow above 3 logical pixels and off-canvas cards. A separate VPN list fixture is captured only after the real empty-state renders, clearly labelled and never used to connect or persist profiles. It is a test screenshot, not evidence of connected servers. The normal release screenshots remain genuine runtime state.

### Layout gate correction
The prior installed smoke test failed with 5 logical px of overflow on VPN Hub (300 + 408 + two 16px trailing margins, viewport 735). The final cards now have zero bottom margin, with more compact AI application tiles and footer. The 3px overflow threshold is unchanged; the smoke test additionally rejects visible cards outside the actual scroll viewport and reports failures for every page together. Screenshots and geometry are uploaded even on failure, but prerelease publication remains blocked by any failed test. This checks layout, not exact pixel equality with the reference.

### Приложения AI Space

В карточке «Мои приложения» нажмите «Добавить приложение». Для подготовленной и запущенной VM NEXUS открывает её Hyper-V консоль. Войдите в свою учётную запись Windows гостя, откройте диск NEXUS и запустите `WorkspaceApps.exe`. Если рабочее пространство уже было открыто до обновления, завершите работу гостевой Windows и снова откройте пространство для подключения нового ISO.

В окне гостя есть Проводник и список «Мои приложения». Установку при необходимости выполните вручную в Windows гостя. Затем выберите EXE установленного приложения на локальном диске гостя. Кнопка «Выбрать установщик…» принимает локальные EXE и MSI и просит отдельное подтверждение перед открытием штатного установщика Windows. Завершите установку в его окне, затем нажмите «Добавить приложение». Если Microsoft Edge уже есть в госте, «Открыть браузер гостя» открывает пустую страницу для ручного поиска через существующую сеть гостя. Запуск требует отдельного нажатия. «Убрать из списка» удаляет только запись текущего профиля. Каталог сохраняется в `%LOCALAPPDATA%\NexusWorkspace\apps.txt` внутри гостя. Хост не читает этот список. Claude и Codex на основном экране остаются непроверенными, пока их наличие не подтверждено в самой среде.

Для ручной сборки ISO сначала соберите приложение на Windows командой `scripts/build-guest-apps.ps1` с .NET SDK 8 и reference assemblies .NET Framework 4.8. Передайте путь к `WorkspaceApps.exe` через `NEXUS_GUEST_APPS_EXE` либо поместите файл в корень checkout.

### Проверка установки приложения в готовой гостевой Windows

Используйте уже разрешённую изолированную VM NEXUS, её текущую сеть и безвредный офлайн-установщик EXE или MSI, который уже находится на локальном диске гостя. Выберите пакет тестового приложения без сетевых операций и с установкой для текущего пользователя. Если только хост располагает пакетом, отложите эту проверку до появления файла в госте через разрешённый процесс.

1. В установленном NEXUS откройте AI Space и нажмите «+ Добавить приложение». Проверьте переход в консоль нужной VM. В гостевой Windows откройте диск NEXUS и запустите `WorkspaceApps.exe`.
2. Нажмите «Выбрать установщик…», укажите тестовый пакет и отмените подтверждение. Интерфейс установщика не должен открыться, запись в каталоге не должна появиться.
3. Повторите выбор, подтвердите открытие и завершите установку в штатном интерфейсе Windows. Затем добавьте EXE тестового приложения из гостя, закройте и снова откройте менеджер. Выберите сохранённую запись и явно запустите приложение.
4. Уберите запись из списка. Проверьте, что приложение осталось установленным. Зафиксируйте версию гостевой Windows, тип пакета и результат каждого шага. CI с инертными файлами проверяет политику подтверждения и параметры запуска, а эта процедура проверяет фактическую установку внутри VM.
