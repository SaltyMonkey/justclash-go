# Security policy

[English](#report-a-vulnerability) · [Русский](#как-сообщить-об-уязвимости)

## Report a vulnerability

**Keep vulnerability details private.** On the JustClash repository page, go to **Security → Report a vulnerability** if available. If you cannot submit a private report, open a public issue asking the maintainer for a private contact channel. A title such as “Private security contact requested” is enough. Leave out the affected component, symptoms, reproduction steps and attachments.

### What to include in the private report

- The affected JustClash and OpenWrt versions. Include the Mihomo version and package format if relevant.
- The affected component, the access or permissions required and the potential impact.
- Minimal steps to reproduce the issue in a test environment, with the expected and observed behavior.
- A workaround or suggested fix, if known.

Use synthetic examples. Remove credentials, subscription links, addresses, domains and device identifiers from any excerpts or screenshots. Keep full configurations, backups and private keys out of the report.

Coordinate disclosure with the maintainer before publishing details or opening a public pull request that reveals the issue.

For guidance on protecting a running installation, see [Security and Access](docs/security.md). For routine bugs, see [Contributing](CONTRIBUTING.md#report-a-bug).

## Как сообщить об уязвимости

**Не публикуйте подробности уязвимости.** На странице репозитория JustClash откройте **Security → Report a vulnerability**, если эта функция доступна. Если отправить приватный отчёт не удаётся, создайте публичное issue с просьбой указать приватный канал связи. Достаточно заголовка «Нужен приватный контакт по вопросу безопасности». Не указывайте затронутый компонент, симптомы и шаги для воспроизведения. Не прикладывайте файлы.

### Что указать в приватном отчёте

- Версии JustClash и OpenWrt, на которых обнаружена проблема. Если это важно для воспроизведения, добавьте версию Mihomo и формат пакета.
- Затронутый компонент, необходимый уровень доступа и возможные последствия.
- Минимальные шаги для воспроизведения в тестовой среде, ожидаемое и фактическое поведение.
- Временное решение или способ исправления, если они известны.

Используйте вымышленные значения в примерах. Удалите из фрагментов текста и скриншотов учётные данные, ссылки на подписки, адреса, домены и идентификаторы устройств. Не прикладывайте к отчёту полные конфигурации, резервные копии и закрытые ключи.

Прежде чем публиковать подробности или открывать публичный pull request, который раскрывает уязвимость, согласуйте публикацию с сопровождающим проекта.

О защите установленного сервиса читайте в [руководстве по безопасности и доступу](docs/security.md). Для обычных ошибок используйте [инструкцию для участников проекта](CONTRIBUTING.ru.md#как-сообщить-об-ошибке).
