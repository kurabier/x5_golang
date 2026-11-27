# Order Service

Бэкенд-сервис заказов на Go (выполнила Алинка Лисянская): создание заказа, получение заказа и списка,
смена статуса по правилам жизненного цикла и история статусов.
Хранилище in-memory, HTTP-роутер — [chi](https://github.com/go-chi/chi).

## Быстрый старт

Требуется Go 1.22+.

```bash
go mod tidy
make run             # или: go run ./cmd/api
```

Сервис слушает порт `8080` (меняется переменной окружения `PORT`):

```bash
PORT=9090 go run ./cmd/api
```

* Swagger UI: <http://localhost:8080/swagger/>
* Спецификация OpenAPI: <http://localhost:8080/swagger/openapi.yaml> (файл `docs/openapi.yaml`)

## Проверка

```bash
go test ./...
go test ./internal/service/... -cover
go vet ./...
go build ./...
```

Или одной командой: `make check`.
Дополнительно: `make test-race`, `make cover-html`.

## API

Формат запросов и ответов — JSON. Каждый ответ содержит заголовок `X-Request-ID`.

| Метод | Путь | Назначение | Успех |
|-------|------|------------|-------|
| GET   | `/health` | Проверка доступности | 200 |
| POST  | `/api/v1/orders` | Создание заказа | 201 |
| GET   | `/api/v1/orders` | Список заказов | 200 |
| GET   | `/api/v1/orders/{id}` | Получение заказа | 200 |
| PATCH | `/api/v1/orders/{id}/status` | Изменение статуса | 200 |
| GET   | `/api/v1/orders/{id}/history` | История статусов | 200 |

### Примеры

Создание заказа:

```bash
curl -s -X POST localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":1,"price":500000},{"name":"Mouse","quantity":2,"price":150000}]}'
```

```json
{
  "id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
  "items": [
    {"name": "Keyboard", "quantity": 1, "price": 500000},
    {"name": "Mouse", "quantity": 2, "price": 150000}
  ],
  "total_price": 800000,
  "status": "new",
  "created_at": "2026-11-27T10:00:00Z",
  "history": [{"status": "new", "changed_at": "2026-11-27T10:00:00Z"}]
}
```

Смена статуса:

```bash
curl -s -X PATCH localhost:8080/api/v1/orders/<id>/status \
  -H 'Content-Type: application/json' -d '{"status":"processing"}'
```

Остальные запросы:

```bash
curl -s localhost:8080/api/v1/orders
curl -s localhost:8080/api/v1/orders/<id>
curl -s localhost:8080/api/v1/orders/<id>/history
```

Ответ списка: `{"orders": [...]}` (пустой список — `[]`, не `null`).
Ответ истории: `{"order_id": "...", "history": [{"status": "...", "changed_at": "..."}]}`.

## Бизнес-правила

**Модель.** Заказ содержит уникальный идентификатор (UUID v4), непустой список позиций,
итоговую стоимость, текущий статус, дату создания и историю статусов.
Цена хранится целым числом в минимальных денежных единицах (копейках).

**Валидация при создании:**

1. список позиций не пустой;
2. название товара заполнено (пробелы по краям обрезаются, а строка из пробелов считается пустой);
3. `quantity > 0`;
4. `price > 0`.

Заказ, у которого `price × quantity` или итоговая сумма переполняет `int64`, отклоняется.

**Итоговая стоимость**, как и требовало задание: `total_price = Σ price × quantity`.

**Жизненный цикл:** также оформлен по заданию:

```

* новый заказ автоматически получает статус `new`, а `completed` и `cancelled` являются конечными статусами;
* то есть существуют только переходы разрешены `new => processing`, `new => cancelled`,
  `processing => completed`, `processing => cancelled`;

**История.** При создании записывается первая запись (`new`, время создания),
далее каждая успешная смена статуса добавляет запись «новый статус + время изменения».
Неудачные попытки в историю не попадают. Записи идут в хронологическом порядке.

## Единый контракт ошибок

```json
{"error": "status transition is not allowed", "code": "INVALID_STATUS_TRANSITION"}
```

| HTTP | code | причина |
|------|------|-------|
| 400 | `INVALID_JSON` | Некорректный JSON, пустое тело, неизвестные поля, лишние данные после объекта, тело > 1 МБ |
| 400 | `VALIDATION_ERROR` | Невалидные данные (сообщение указывает поле, например `items[0].quantity: must be greater than 0`) |
| 404 | `ORDER_NOT_FOUND` | Заказ не найден |
| 404 | `NOT_FOUND` | Неизвестный маршрут |
| 405 | `METHOD_NOT_ALLOWED` | Метод не поддерживается маршрутом |
| 409 | `INVALID_STATUS_TRANSITION` | Недопустимый переход статуса |
| 500 | `INTERNAL_ERROR` | Неожиданная внутренняя ошибка или паника |

Внутренние детали клиенту не возвращаются: при 500 тело всегда
`{"error":"internal server error","code":"INTERNAL_ERROR"}`, а причина логируется.
Доменные ошибки сопоставляются с HTTP-кодами через `errors.Is` / `errors.As`
(`internal/handler/response.go`).

## Архитектура

```
HTTP request → handler → service → repository → in-memory storage
```

| Слой | Пакет | Ответственность |
|------|-------|-----------------|
| handler | `internal/handler` | Читает HTTP-запрос, проверяет формат JSON, вызывает сервис, формирует ответ, преобразует ошибки в HTTP-коды; middleware |
| service | `internal/service` | Бизнес-логика: валидация, расчёт стоимости, проверка переходов статусов, формирование истории |
| repository | `internal/repository/memory` | Хранение заказов, получение по ID и списком |
| domain | `internal/order` | Модели `Order`, `Item`, `StatusChange`, доменные ошибки, интерфейс `Repository` |

* Зависимости передаются через конструкторы: `memory.NewOrderRepository()` →
  `service.New(repo)` → `handler.NewRouter(svc, logger)`; сборка — в `cmd/api/main.go`.
* Репозиторий описан интерфейсом `order.Repository`; хендлер зависит от интерфейса
  `handler.OrderService`, поэтому каждый слой тестируется с подменой соседнего.
* Смена статуса атомарна: `Repository.Update` выполняет «прочитать → проверить переход →
  записать» под одной блокировкой, поэтому два параллельных PATCH не могут нарушить
  правила переходов (есть тест на конкурентный доступ).
* Репозиторий возвращает глубокие копии, поэтому код снаружи не может изменить хранилище
  в обход сервиса.
* Время и генератор ID внедряются в сервис через опции (`WithClock`, `WithIDGenerator`) —
  это делает тесты детерминированными.

## Надёжность и наблюдаемость

Middleware (порядок: `RequestID → Logging → Recovery`):

* **RequestID** — берёт `X-Request-ID` из запроса или генерирует, кладёт в контекст и в ответ;
* **Logging** — структурированный JSON-лог (`log/slog`) на каждый запрос с полями
  `method`, `path`, `status`, `duration`, `request_id`;
* **Recovery** — перехватывает панику, пишет её в лог со стеком и возвращает безопасный 500.

Пример строки лога:

```json
{"time":"2026-11-27T10:00:00Z","level":"INFO","msg":"http request","method":"POST","path":"/api/v1/orders","status":201,"duration":182400,"request_id":"9f1c..."}
```

Сервер корректно завершается по `SIGINT`/`SIGTERM` (graceful shutdown) и имеет таймауты чтения/записи.

## Тесты

Table-driven тесты лежат рядом с кодом:

* `internal/service/order_service_test.go` — все обязательные сценарии:
  успешное создание; создание без позиций; пустое название; нулевые и отрицательные
  `quantity` и `price`; расчёт итоговой стоимости (включая переполнение); получение
  существующего и отсутствующего заказа; список заказов; допустимые переходы; недопустимые
  переходы (полный перебор 4×4); запрет изменения конечного статуса; добавление записей
  в историю; хронологический порядок истории; проброс ошибок репозитория; конкурентная смена статуса.
* `internal/repository/memory/order_repository_test.go` — хранилище: дубликаты, копии,
  порядок, атомарный `Update`, отменённый контекст.
* `internal/handler/router_test.go` — HTTP-коды и формат ошибок для всех маршрутов,
  сокрытие внутренних ошибок, recovery и поля лога, Swagger.

## Структура проекта

```
.
├── cmd/api/main.go                         # точка входа и сборка зависимостей
├── docs/
│   ├── docs.go                             # раздача Swagger UI и спецификации (go:embed)
│   ├── openapi.yaml                        # спецификация OpenAPI 3
│   ├── swagger.html                        # страница Swagger UI
│   └── README.md
├── internal/
│   ├── handler/
│   │   ├── middleware.go                   # request id, логирование, recovery
│   │   ├── order_handler.go                # хендлеры и DTO
│   │   ├── response.go                     # JSON-ответы и маппинг ошибок
│   │   ├── router.go                       # маршруты chi
│   │   └── router_test.go
│   ├── order/
│   │   ├── errors.go                       # доменные ошибки
│   │   ├── model.go                        # Order, Item, StatusChange, Status
│   │   └── repository.go                   # интерфейс Repository
│   ├── repository/memory/
│   │   ├── order_repository.go             # in-memory реализация
│   │   └── order_repository_test.go
│   └── service/
│       ├── order_service.go                # бизнес-логика
│       └── order_service_test.go
├── .gitignore
├── go.mod / go.sum
├── Makefile
└── README.md
```
