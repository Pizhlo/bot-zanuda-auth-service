# BZ-236. Проверка прав через Postman

[Импортировать коллекцию BZ-236](BZ-236.postman_collection.json) · [Контракт и примеры HTTP](../decisions-api.md)

Сервис отвечает на `POST {{base_url}}/api/v0/decisions/check`. Один запрос описывает 1–100 действий **одного** пользователя. Решение попадает в историю. Сервис не переименовывает пространство, не меняет роли и не останавливает напоминание.

## 1. Подготовьте изолированное локальное окружение

Используйте тестовые БД и хранилище OpenFGA. Понадобятся auth-service из BZ-236 и соседний репозиторий [pytests из BZ-237](https://github.com/Pizhlo/bot-zanuda-pytests/tree/BZ-237). Для сервиса и pytests подготовьте согласованные локальные `config.yaml` по [инструкции запуска](../../README.md). Проверьте адреса PostgreSQL, OpenFGA, RabbitMQ и Vault, имя хранилища и порт HTTP. Для чистой БД нужна актуальная миграция 000006 с `checks JSONB`. В OpenFGA используйте [модель этой версии](../../fga/auth-model.fga) и её действующий model ID.

В первом терминале из auth-service выполните следующие команды. Дождитесь готовности сервиса.

```sh
make containers-up
make run
```

Во втором терминале из pytests с установленным окружением Python 3.13 и uv загрузите SQL.

```sh
make test-data-auth-service-up
```

Файлы `testdata/auth-service/*.up.sql` создают тестовые пары пользователя и Telegram, пространства, членство и заметки в PostgreSQL. Сам по себе этот шаг не создаёт тестовый граф OpenFGA и чужое напоминание из `test_viewer_record_batch`. Данные `actors`, `spaces` и `foreign_records` удаляются после pytest. Идентификаторы из старого прогона не подходят.

## 2. Получите временные роли и записи

В том же терминале pytests выполните блок целиком в bash или zsh. Он открывает существующие фикстуры BZ-237 с их штатной очисткой. Получатся три зарегистрированных пользователя, shared с владельцем, администратором и зрителем, personal владельца и две записи владельца в shared. В БД не требуются тексты этих записей.

```sh
uv run --frozen python - <<'PY'
from contextlib import ExitStack, contextmanager
from inspect import unwrap
from src.models.decision import Role
from tests.fixtures.decision_actors import registered_actors
from tests.fixtures.decision_records import foreign_records
from tests.fixtures.decisions import spaces
from tests.fixtures.openfga import openfga

with ExitStack() as stack:
    client = stack.enter_context(contextmanager(unwrap(openfga))())
    actors = stack.enter_context(registered_actors((Role.OWNER, Role.ADMIN, Role.VIEWER)))
    graph = stack.enter_context(contextmanager(unwrap(spaces))(client, actors))
    note, reminder = stack.enter_context(contextmanager(unwrap(foreign_records))(client, actors, graph))
    values = dict(shared_space_id=graph["shared"], personal_space_id=graph["personal"],
                  note_id=note, reminder_id=reminder)
    for role, actor in actors.items():
        values[role.value + "_id"] = actor.user_id
        values[role.value + "_telegram_id"] = str(actor.telegram_id)
    for key, value in values.items():
        print(f"{key} = {value}")
    print("Оставьте терминал открытым. После проверки нажмите Enter для очистки.")
    with open("/dev/tty") as terminal:
        terminal.readline()
PY
```

Оставьте терминал открытым до конца работы. Блок использует подключение из pytests и временные UUID. Не запускайте его на рабочей БД. Для собственного подготовленного графа можно указать существующие ID с теми же ролями и отношениями. Пары идентификаторов находятся в `users.telegram.user_id` и `users.telegram.tg_id`. Членство и родительские связи должны существовать именно в OpenFGA.

## 3. Импортируйте коллекцию и получите токен

В Postman выберите **Import → Files** и откройте [BZ-236.postman_collection.json](BZ-236.postman_collection.json). Используйте локальные значения переменных коллекции. Проверьте, что одноимённые переменные окружения их не перекрывают. Не публикуйте секрет и полученный токен.

| Переменные | Откуда взять |
|---|---|
| `base_url` | Корень адреса запущенного сервиса без завершающего слеша и пути API. По умолчанию `http://127.0.0.1:8080` |
| `client_id`, `client_secret` | Активный сервисный клиент со scope `bot`. По умолчанию клиент `bot`. В локальном Vault возьмите `api_key` по пути `<auth_clients_path>/<client_id>` в настроенном KV mount |
| `owner_id`, `owner_telegram_id` | Пара владельца из терминала |
| `viewer_id`, `viewer_telegram_id` | Пара зрителя из терминала |
| `admin_id`, `admin_telegram_id` | Пара администратора из терминала |
| `shared_space_id`, `personal_space_id`, `note_id`, `reminder_id` | Остальные четыре строки из терминала |
| `actor_role` | Для запроса «Общее пространство — сменить пользователя» выберите `viewer`, `admin` или `owner`. Остальные сценарии выбирают нужную пару автоматически |
| `service_token`, `empty_uuid` | Оставьте исходные значения. Первое поле заполняет Login. Нулевой UUID нужен только для отрицательного запроса |

Отправьте **Авторизация → Login**. При HTTP 200 скрипт сохраняет `access_token` в `service_token`. Решения наследуют Bearer Auth коллекции, кроме явной проверки без токена. Login не регистрирует Telegram-пользователей. Если срок действия токена истёк, повторите Login.

## 4. Проверьте решения

Запускайте запросы кнопкой **Send** или всю коллекцию через **Run collection** с одной итерацией. Ожидания приведены в описаниях запросов. Результаты видны в **Test Results**. Перед каждым решением создаётся один UUID для `X-Request-ID` и `request_id`. Для создания пространства и неизвестной заметки генерируются отдельные новые UUID.

| Папка или сценарий | Ожидаемое поведение |
|---|---|
| Одиночные проверки | Разрешённые поля заметки и напоминания, запрет timestamp, остановка своего напоминания, чтение без причин, защита personal. Создание shared разрешено. Первый personal для viewer разрешён, второй для владельца запрещён |
| Все разрешены / все запрещены | HTTP 200 для обоих пакетов. Проверяются все элементы, порядок и причины |
| Зритель и чужие записи | Чтение заметки разрешено, остановка напоминания запрещена, чтение того же напоминания разрешено. При `include_reasons=true` коды отражают эти решения. При `false` и без `options` каждый `reasons` пуст. Сохранён также вариант с двумя чтениями в начале |
| Смешанные причины | `rename` — deny с `forbidden_fields`, `A` — allow с `allowed_via_fga_relation`, `missing` — deny с `denied_by_fga_relation`, `a` — allow с `allowed_via_fga_relation` |
| Повторные чтения | Один ресурс, три отдельных результата с исходными ID |
| Права участников | Администратор может изменить роль зрителя. Для владельца — deny с `protected_space_owner` |
| Граничные значения | Скрипт генерирует чтения одного пространства с уникальными ID. Для 1, 50, 51 и 100 ожидается HTTP 200. Для 0 и 101 — HTTP 400 |
| Ошибки валидации | HTTP 400 `invalid_request` для неверных ID, формата, типа, роли и маски. U+0000 даёт путь `checks[1].action.attributes.field_mask[1]`. Решения и частичных результатов нет |
| Ошибки аутентификации и идентификации | Без токена — 401, при подмене субъекта — 403, без заголовка Telegram или при несовпадении его копии — 400 |

## 5. Сверьте историю и завершите работу

Скопируйте оба UUID из успешного ответа. В psql, подключённом к **той же тестовой БД**, выполните запрос и введите UUID по приглашениям.

```sql
\prompt 'request_id ' request_id
\prompt 'decision_id ' decision_id
SELECT decision_id, request_id, subject_id, client_id, created_at,
       policy_version, authorization_model_id, jsonb_pretty(checks) AS checks
FROM auth.decisions
WHERE request_id = :'request_id'::uuid
  AND decision_id = :'decision_id'::uuid;
```

Ожидается одна строка, UUID субъекта из тела запроса, версии из `meta` и все действия в исходном порядке. JSONB сохраняет полные причины и при скрытых объяснениях в HTTP. При повторе одного `request_id` возможны разные `decision_id`. Для ошибочного запроса с новым UUID проверьте отсутствие строки только по `request_id`.

Нажмите Enter в терминале подготовки. Фикстуры уберут временные отношения и пользователей. История ручных решений и базовый SQL остаются в тестовой БД. Очистите локальные значения секрета и токена в Postman. Остановите запущенный вами сервис и его зависимости по [инструкции репозитория](../../README.md).

## Если нужно подготовить минимальные отношения вручную

Для отдельной проверки синхронизации вне коллекции возьмите новые UUID объектов. Используйте локальные тестовые данные и существующий `POST /api/v0/resources/update`. Для нового shared сначала получи allow от check с `checks[0].action.name=create`, `checks[0].resource.type=space`, новым UUID ресурса; скопируй `decision_id` в следующий запрос. Владелец должен совпадать с пользователем из заголовка.

```json
{
  "request_id": "{{$guid}}",
  "idempotency_key": "{{$guid}}",
  "decision_id": "UUID из ответа check",
  "resource": {"type": "space", "id": "{{shared_space_id}}", "attributes": {"space_type": "shared"}},
  "relations": {"owner": {"type": "user", "id": "{{owner_id}}"}},
  "operation": "create",
  "change_type": "resource_added",
  "context": {"source_service": "postman", "event_type": "SPACE_CREATED"}
}
```

Для note сначала проверь `note:create` с будущим `note_id` и `checks[0].resource.attributes.space_id={{shared_space_id}}`. Затем синхронизируй создание:

```json
{
  "request_id": "{{$guid}}",
  "idempotency_key": "{{$guid}}",
  "decision_id": "UUID из ответа note:create check",
  "resource": {"type": "note", "id": "{{note_id}}"},
  "relations": {
    "owner": {"type": "user", "id": "{{owner_id}}"},
    "parent": {"type": "space", "id": "{{shared_space_id}}"}
  },
  "operation": "create",
  "change_type": "resource_added",
  "context": {"source_service": "postman", "event_type": "NOTE_CREATED"}
}
```

Для reminder замени тип/ID и event_type на `reminder`, `reminder_id`, `REMINDER_CREATED`. Для personal используй `space_type: "personal"` и отдельные UUID пространства/его записей. Перед созданием заполни переменные новыми UUID. В `written_tuples` при создании пространства проверь общую отметку `space:<id>#created@user:*`, owner и нужный тип. Для personal там же должна быть отметка владельца `has_personal_space`. Второй синхронный или параллельный create того же UUID получит 409. `decision_id` пока служит корреляции, идемпотентность UpdateResource и универсальная синхронизация изменений участников реализуются отдельно; роли editor/viewer подготавливаются внешними тестовыми фикстурами, а не обещанным здесь member-write.

## Что означает защита от второго родителя

В нормальных данных запись относится к одному пространству. OpenFGA, однако, допускает одновременно `note:N#space@space:personal-A` и `note:N#space@space:shared-B`: модель сама не проверяет количество таких связей. Обычно разрешения от родителей объединяются, и участник B мог бы получить доступ к личной записи A.

`foreign_personal` и `blocked_by_personal` вычитают доступ через чужой personal из публичных прав записи. Даже разрешение через shared-B не открывает её пользователю B. Это защита приватности при ошибочных/конкурирующих tuples, а не поддержка нескольких пространств у одной записи и не исправление повреждённых данных. Для ручной регрессии подготовь такие tuples во внешней тестовой фикстуре и проверь чужим пользователем read/update/delete, а у reminder также stop: везде должен быть deny.

Матрица публичных решений проверяется в pytests на реальном OpenFGA. Интеграционные тесты CLI и миграции графа выполняются в auth-service.
