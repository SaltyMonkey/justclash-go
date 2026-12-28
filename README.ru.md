<div align="center">

<p><a href="README.md">English</a> · <strong>Русский</strong></p>

<img src=".github/assets/logo.png" alt="Логотип JustClash" width="220"/>

# JustClash

**Сервис оркестрации трафика на Go и нативный интерфейс LuCI для Mihomo на OpenWrt**

Управляйте прозрачной маршрутизацией, DNS, исходящими подключениями, наборами правил и полным жизненным циклом Mihomo прямо из OpenWrt — без сторонних панелей управления.

<p>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPL--2.0-2563eb?style=flat-square" alt="Лицензия: GPL-2.0"/></a>
  <a href="https://openwrt.org"><img src="https://img.shields.io/badge/OpenWrt-24.x%20IPK%20%7C%2025.x%20APK-10b981?style=flat-square" alt="OpenWrt 24.x и 25.x"/></a>
  <a href="src/go.mod"><img src="https://img.shields.io/badge/Go-1.27-00add8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.27"/></a>
  <a href="#поддерживаемые-архитектуры"><img src="https://img.shields.io/badge/Targets-16%20arches-64748b?style=flat-square" alt="16 архитектур"/></a>
</p>

<p>
  <a href="https://github.com/SaltyMonkey/justclash-go/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/SaltyMonkey/justclash-go/ci.yml?branch=main&amp;style=flat-square&amp;label=CI" alt="Статус CI"/></a>
  <a href="https://github.com/SaltyMonkey/justclash-go/releases/latest"><img src="https://img.shields.io/github/v/release/SaltyMonkey/justclash-go?filter=%21%2A_rc%2A&amp;sort=date&amp;display_name=tag&amp;style=flat-square&amp;label=Release" alt="Последний релиз"/></a>
  <a href="https://github.com/SaltyMonkey/justclash-go/releases"><img src="https://img.shields.io/github/v/release/SaltyMonkey/justclash-go?include_prereleases&amp;filter=%2A_rc%2A&amp;sort=date&amp;display_name=tag&amp;style=flat-square&amp;label=RC&amp;color=f97316" alt="Последний RC"/></a>
  <a href="https://github.com/MetaCubeX/mihomo/releases/latest"><img src="https://img.shields.io/github/v/release/MetaCubeX/mihomo?sort=date&amp;display_name=tag&amp;style=flat-square&amp;label=Mihomo&amp;color=7c3aed" alt="Последний релиз Mihomo"/></a>
</p>

<p>
  <a href="#возможности">Возможности</a> ·
  <a href="#быстрый-старт">Быстрый старт</a> ·
  <a href="#архитектура">Архитектура</a> ·
  <a href="#скриншоты">Скриншоты</a> ·
  <a href="#обзор-cli">CLI</a> ·
  <a href="#поддерживаемые-архитектуры">Архитектуры</a> ·
  <a href="#документация">Документация</a> ·
  <a href="DISCLAIMER.md">Отказ от ответственности</a>
</p>

</div>

---

> [!IMPORTANT]
> JustClash управляет только локальной маршрутизацией и конфигурацией на вашем роутере. Проект **не** предоставляет удалённые серверы, подписки, учётные данные или предустановленные внешние маршруты.

> [!WARNING]
> Перед установкой изучите [Security and access (EN)](docs/security.md): права администратора, TLS для контроллера, защита входящих портов, работа с учётными данными и риски внешних ресурсов.
>
> При установке и обновлении загружаются сторонние компоненты и данные (ядро Mihomo, дашборды, наборы правил, geodata и указанные вами подписки). HTTPS и проверка контрольных сумм снижают транспортные риски и проверяют целостность, но не гарантируют безопасность стороннего содержимого.

> [!CAUTION]
> **Отказ от ответственности / Disclaimer** — Этот некоммерческий образовательный и исследовательский проект предоставляется **«КАК ЕСТЬ»**. Перед использованием ознакомьтесь с полным двуязычным документом [Disclaimer / Отказ от ответственности](DISCLAIMER.md).

## Обзор

JustClash связывает нативную систему конфигурации OpenWrt (**UCI**) с ядром **Mihomo** через лёгкий статический **Go-оркестратор** (`justclash`). При запуске и перезагрузке он проверяет конфиг, выполняет preflight-проверки, компилирует runtime-конфиг (JSON), настраивает **nftables** (`fw4`), policy routing и **dnsmasq**, следит за работой Mihomo и предоставляет живое управление через локальный Unix-сокет.

Сервисом можно управлять через нативный интерфейс **LuCI** или полностью без веб-интерфейса (headless) — через `service`, `uci`, `ubus` и CLI `justclash` (он рассчитан на скрипты и автоматизацию, в первую очередь для управления outbounds, inbounds, правилами и живым состоянием).

> Сохранённые настройки и управление сервисом доступны, даже когда Mihomo остановлен; живые данные (ноды, правила, соединения, логи в реальном времени) требуют доступного API ядра. См. [LuCI Page Availability (EN)](docs/luci/README.md).

## Возможности

| Раздел | Функция | Подробности |
| :--- | :--- | :--- |
| **Ядро и цикл работы** | Статический Go-оркестратор | Единый статический бинарник (`CGO_ENABLED=0`) под управлением `procd`, с живым reload/repair и Unix-сокетом (`/tmp/justclash/control.sock`) |
| | Проверки и восстановление | Preflight-проверки (backoff проверки портов: `250 мс` → `500 мс` → `1 с`), ожидание WAN, отложенный запуск и неблокирующий контроль Mihomo раз в `30 с`. В режиме `procd` при серии сбоев выполняет до 3 автоперезапусков (`1 с`, `3 с`, затем `10 с`), сбрасывая счётчик после 30 с работы при падениях, после успешного ответа `GET /version` при зависании сокета либо при ручном рестарте/перезагрузке конфига |
| | Откат и очистка | При ошибке применения сети или остановке удаляет правила `nftables`/маршрутизации JustClash и возвращает прежние настройки `dnsmasq` (после этого трафик может идти в обход прокси) |
| **Трафик и DNS** | Выборочный `nftables` (`fw4`) | TProxy + policy routing для Fake-IP, указанных адресов/источников, клиентских интерфейсов, исключений, правил DoH/DoT/DoQ/QUIC/NTP (`doh.json`) и живого обновления `ipcidr/text` rulesets через `fsnotify` |
| | Управляемый `dnsmasq` | Атомарная UCI-настройка пересылки с бэкапом/восстановлением при остановке и защитой от внешних правок |
| | DNS в Mihomo | Fake-IP, статические `hosts`, списки upstream-серверов, `nameserver_policy` и опциональный импорт `/etc/hosts` |
| **Маршрутизация** | Гибкие outbounds и правила | URI-ссылки, JSON-outbounds, цепочки прокси, `direct://` fwmark handoff, HTTP proxy-провайдеры, локальные и удалённые rule-провайдеры/rulesets, списки блокировки и geodata |
| **Веб и CLI** | Нативный LuCI | 13 CSR-страниц (Status с live-графиками, Nodes, Connections, Rules, Rule providers, Routing, Rulesets, DNS, Proxy, Inbounds, Service, Service logs, Realtime logs) плюс виджет в `Status → Overview`; переподключение WebSocket с backoff (`1 с` → `2 с` → `5 с` → `10 с`) |
| | Headless CLI и `ubus` | LuCI не обязателен; скриптовый CLI для outbounds, inbounds, правил и live-управления, плюс UCI, `/etc/init.d/justclash` и `ubus` (`justclash`) |
| **Эксплуатация** | Расписание, бэкапы и ресурсы | Синхронизация `cron` (`justclash schedule`), `backup`/`restore` с валидацией JSON и откатом, обновление ядра и каталогов с потоковой проверкой SHA-256 |
| | Диагностика и просмотр | Отчёты `diag` с редактированием чувствительной топологии, потоковый redacted-просмотр конфига с сохранением порядка ключей, проверки сокетов/портов/nftables/маршрутов, системные и live-логи |
| **Безопасность** | Авторизация и TLS | Авторизация API-контроллера и команда `justclash cert` для импорта сертификатов `uhttpd` или генерации self-signed SAN-сертификатов |
| **Дистрибуция** | Пакеты и локализация | OpenWrt `24.x` (`.ipk`) и `25.x` (`.apk`) для 16 архитектур CPU с `SHA256SUMS`; пакеты перевода для **английского** (встроен), **русского** (`ru`) и **упрощённого китайского** (`zh_Hans`) |

## Быстрый старт

### Онлайн-установщик (рекомендуется)

Подключитесь к роутеру по SSH и выполните (требуется подстановка процессов `<()`, поддерживается в `bash`/`zsh` и современном BusyBox `ash` с `ASH_BASH_COMPAT`):

```sh
sh <(wget -qO- 'https://raw.githubusercontent.com/SaltyMonkey/justclash-go/refs/heads/main/service.sh')
```

> [!NOTE]
> По умолчанию `service.sh` запрашивает последний **стабильный** релиз (`/releases/latest`) и пропускает prerelease (`*_rc*`). Чтобы установить пререлиз или конкретную версию (добавьте `--yes` для установки без вопросов на английском языке):
>
> ```sh
> sh <(wget -qO- 'https://raw.githubusercontent.com/SaltyMonkey/justclash-go/refs/heads/main/service.sh') install --version 1.0.0_rc2
> ```
>
> Если ваш shell не поддерживает `<()`, сначала скачайте скрипт в `/tmp/service.sh`:
>
> ```sh
> wget -qO /tmp/service.sh 'https://raw.githubusercontent.com/SaltyMonkey/justclash-go/refs/heads/main/service.sh'
> sh /tmp/service.sh install --version 1.0.0_rc2
> ```

Установщик:
1. Определяет пакетный менеджер (`opkg` / `apk`) и архитектуру CPU роутера (из 16 Go-таргетов).
2. Скачивает подходящие пакеты `justclash`, `luci-app-justclash` и опциональный языковой пакет, проверяя `SHA256SUMS`.
3. По умолчанию устанавливает облегчённое ядро Mihomo (`SaltyMonkey/justclash-core-slim`) — источник можно изменить в LuCI.

В интерактивном режиме установщик спросит, какой перевод установить; в автоматическом ставится английский пакет LuCI. После завершения обновите страницу LuCI и откройте **Services → JustClash**.

### Ручная установка

Скачайте файлы из **одного и того же релиза** на странице [Releases](https://github.com/SaltyMonkey/justclash-go/releases):

- `justclash-<version>-linux-<arch>.{ipk,apk}` — статический Go-оркестратор под ваш CPU (упакован с `PKGARCH:=all`)
- `luci-app-justclash-<version>.{ipk,apk}` — опциональный веб-интерфейс LuCI
- `luci-i18n-justclash-{ru,zh}-<version>.{ipk,apk}` — опциональные переводы интерфейса
- `SHA256SUMS` — манифест контрольных сумм

После ручной установки пакетов загрузите ядро Mihomo через **Services → JustClash → Status → Update core** или по SSH:

```sh
justclash resources core update
```

### Первая настройка

1. Следуйте [Getting Started (EN)](docs/getting-started.md), чтобы установить пакеты и ядро Mihomo.
2. Прочитайте [Architecture & Lifecycle (EN)](docs/architecture.md), чтобы понимать, какой трафик попадает в Mihomo.
3. Далее выберите [LuCI guide (EN)](docs/luci/first-setup.md) или [Headless guide (EN)](docs/headless/README.md).

## Архитектура

```mermaid
flowchart LR
    UCI["Настройки UCI и LuCI"] --> Orch["justclash (procd Go-оркестратор)"]
    Cron["cron (justclash schedule)"] <-->|"control.sock"| Orch
    RPC["rpcd / ubus (justclash)"] <-->|"control.sock и mihomo.sock"| Orch
    Orch --> Config["/tmp/justclash/config.json"]
    Orch --> Net["nftables (fw4) и policy routing"]
    Orch --> DNS["Хуки dnsmasq"]
    Orch <-->|"control.sock (0600)"| Ctrl["status / config/*/redacted / reload / core/restart / repair / bypass / backup / data / stop"]
    Orch <-->|"mihomo.sock"| Core["Ядро Mihomo"]
    Config --> Core
    Core <-->|"HTTP(S) / WebSocket API"| UI["LuCI (13 CSR-страниц)"]
    Core <-->|"mihomo.sock"| CLI["justclash runtime CLI"]
    Core --> Providers["Proxy- и rule-провайдеры"]
```

Оркестратор управляет всем циклом работы: валидация конфигурации, preflight-проверки, генерация `/tmp/justclash/config.json`, синхронизация cron (`justclash schedule`), управление состоянием firewall/routing/DNS, watcher'ы ruleset (`fsnotify`), IP контроллера (`netlink`) и состояния интерфейсов (`netlink`) с автоперезапуском/переподпиской по backoff (`1 с` → `1 ч`) и повторной синхронизацией, контроль процесса Mihomo, управление через Unix-сокеты и корректная очистка при остановке. Подробнее: [Architecture & Lifecycle (EN)](docs/architecture.md), [Sockets (EN)](docs/headless/sockets.md) и [Automation (EN)](docs/headless/automation.md).

## Скриншоты

<p align="center">
  <img src=".github/assets/screenshots/status.png" alt="Страница статуса JustClash" width="900"/>
</p>

<details>
<summary><b>Другие скриншоты (Nodes, Routing, Connections, Rulesets, Logs)</b></summary>

<br/>

| Ноды | Маршрутизация |
| :---: | :---: |
| ![Выбор нод](.github/assets/screenshots/nodes.png) | ![Настройка маршрутизации](.github/assets/screenshots/routing.png) |

| Соединения | Наборы правил |
| :---: | :---: |
| ![Активные соединения](.github/assets/screenshots/connections.png) | ![Настройка rulesets](.github/assets/screenshots/rulesets.png) |

| Логи сервиса | Логи в реальном времени |
| :---: | :---: |
| ![Логи сервиса](.github/assets/screenshots/service_logs.png) | ![Логи в реальном времени](.github/assets/screenshots/realtime_logs.png) |

</details>

## Обзор CLI

Для обычного управления сервисом используйте стандартные команды OpenWrt:

```sh
service justclash start | stop | restart | reload | enable | disable | status
```

Прямые команды бинарника `justclash` разбиты на пять групп:

| Группа | Команды | Назначение |
| :--- | :--- | :--- |
| **Service Management** | `start`, `stop`, `runtime`, `schedule`, `version` | Жизненный цикл оркестратора, live-управление Mihomo, синхронизация cron и версии |
| **Live Control** | `reload`, `repair`, `bypass` | Команды через `control.sock` (требуют запущенного оркестратора) |
| **Configuration** | `config`, `cert` | Инициализация/записи/маршруты/rulesets конфига и настройка TLS для контроллера |
| **Resources** | `resources` | Проверка, обновление и удаление ядра Mihomo, обновление встроенных данных и каталогов |
| **Diagnostics & Logs** | `diag`, `logs`, `debug` | Проверка состояния, безопасные диагностические отчёты и просмотр логов |

Для просмотра точных флагов и подкоманд выполните `justclash --help` на роутере. Описание RPC-интерфейса: [ubus API reference (EN)](docs/headless/ubus.md).

## Поддерживаемые архитектуры

В релизах собираются статические Linux-бинарники (`CGO_ENABLED=0`) для всех 16 целей ниже, и каждый упаковывается в `.ipk` (OpenWrt 24.x) и `.apk` (OpenWrt 25.x).

<details>
<summary><b>Показать все 16 целей сборки</b></summary>

<br/>

| Цель релиза | `GOARCH` | Доп. переменные Go | Опциональный UPX |
| :--- | :--- | :--- | :---: |
| `386` | `386` | — | Да |
| `amd64` | `amd64` | — | Да |
| `arm64` | `arm64` | — | Да |
| `armv5` | `arm` | `GOARM=5` | Да |
| `armv6` | `arm` | `GOARM=6` | Да |
| `armv7` | `arm` | `GOARM=7` | Да |
| `loong64` | `loong64` | — | Нет |
| `mips-hardfloat` | `mips` | `GOMIPS=hardfloat` | Да |
| `mips-softfloat` | `mips` | `GOMIPS=softfloat` | Да |
| `mips64` | `mips64` | `GOMIPS64=hardfloat` | Нет |
| `mips64le` | `mips64le` | `GOMIPS64=hardfloat` | Нет |
| `mipsle-hardfloat` | `mipsle` | `GOMIPS=hardfloat` | Да |
| `mipsle-softfloat` | `mipsle` | `GOMIPS=softfloat` | Да |
| `ppc64le` | `ppc64le` | — | Нет |
| `riscv64` | `riscv64` | — | Нет |
| `s390x` | `s390x` | — | Нет |

> Релизные сборки по умолчанию поставляются без UPX, чтобы Linux подкачивал страницы кода с flash вместо распаковки всего бинарника в анонимную RAM. Опциональное сжатие UPX (`upx --best --lzma` + `upx -t`) остаётся доступно через `use_upx=true` (`workflow_dispatch`) или `USE_UPX=1` для целей, отмеченных **Да** выше.

</details>

## Структура проекта

| Путь | Описание |
| :--- | :--- |
| `src/` | Go-модуль (`cmd/`, `app/`, `internal/`): оркестратор, генератор конфига, хуки nftables/routing/dnsmasq, диагностика и CLI |
| `justclash/` | Пакет OpenWrt, init-скрипт `procd`, бэкенд `rpcd` (`justclash`), базовый конфиг UCI и встроенные JSON-каталоги |
| `luci-app-justclash/` | Фронтенд LuCI CSR (13 страниц), клиенты RPC/Mihomo API, ESLint и переводы `en` / `ru` / `zh_Hans` |
| `service.sh` | Онлайн-установщик, определение архитектуры, проверка контрольных сумм и обновление ядра |
| `docs/` | Документация и справочники: общие, `luci/` и `headless/` (на английском) |
| `.github/workflows/` | CI-проверки (`go vet/test/build`, LuCI ESLint) и мультиархитектурный пайплайн релиза IPK/APK |

## Документация

> Подробная документация в каталоге `docs/` ведётся на английском языке.

| Тема | Документ |
| :--- | :--- |
| Оглавление документации | [docs/README.md (EN)](docs/README.md) |
| Установка и загрузка ядра | [Getting started (EN)](docs/getting-started.md) |
| Архитектура, перехват и жизненный цикл | [Architecture & Lifecycle (EN)](docs/architecture.md) |
| Безопасность и внешние ресурсы | [Security and access (EN)](docs/security.md) |
| Проблемы запуска и диагностика | [Troubleshooting (EN)](docs/troubleshooting.md) |
| **LuCI (веб-интерфейс)** | [Overview (EN)](docs/luci/README.md) · [First setup (EN)](docs/luci/first-setup.md) · [Routing & rules (EN)](docs/luci/routing-and-rules.md) · [DNS & exclusions (EN)](docs/luci/dns-and-exclusions.md) · [Maintenance & TLS (EN)](docs/luci/maintenance-and-tls.md) |
| **Headless (SSH / CLI)** | [Overview (EN)](docs/headless/README.md) · [CLI (EN)](docs/headless/cli.md) · [UCI (EN)](docs/headless/uci.md) · [Recipes (EN)](docs/headless/recipes.md) · [Maintenance & TLS (EN)](docs/headless/maintenance-and-tls.md) · [Sockets (EN)](docs/headless/sockets.md) · [Automation (EN)](docs/headless/automation.md) · [ubus API (EN)](docs/headless/ubus.md) |

## Совместимость и лицензия

- **OpenWrt**: **24.x** (OPKG / `.ipk`) и **25.x** (APK / `.apk`).
- **Лицензия**: распространяется под лицензией [GPL-2.0](LICENSE).
