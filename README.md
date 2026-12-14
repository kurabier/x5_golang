# Order Service

Сервис заказов на Go (выполнила Алинка Лисянская): создание и получение заказов, смена статуса, история статусов.
Стек: Go, PostgreSQL 16, chi, pgx, goose, Docker Compose.

## Запуск

Через Docker Compose:

```bash
cp .env.example .env
docker compose up --build
```

Сервис `http://localhost:8080`, Swagger `http://localhost:8080/swagger/`.
Миграции применяются при старте.

Локально (Go 1.26+), база в Docker:

```bash
docker run -d --name order-service-db \
  -e POSTGRES_USER=orders -e POSTGRES_PASSWORD=orders -e POSTGRES_DB=orders \
  -p 5432:5432 postgres:16-alpine

STORAGE=postgres \
DATABASE_URL='postgres://orders:orders@localhost:5432/orders?sslmode=disable' \
go run ./cmd/api
```

Без базы: `make run` (хранилище в памяти).

## Переменные окружения

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `PORT` | `8080` | Порт сервера |
| `STORAGE` | `memory` | `postgres` или `memory` |
| `DATABASE_URL` | — | Строка подключения, обязательна при `STORAGE=postgres` |
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | `orders` / — / `orders` | База в Docker Compose, пароль обязателен |

Шаблон `.env.example`, сам `.env` не коммитится.

## Тесты и качество кода

```bash
go test ./...                          # модульные и API-тесты
go test ./internal/service/... -cover  # покрытие сервисного слоя
make cover-all                         # покрытие по всему проекту
go vet ./...
go build ./...
make test-integration                  # интеграционные и API-тесты на PostgreSQL
make lint                              # golangci-lint
```

Без базы интеграционные тесты пропускаются. `make test-integration` сам поднимает временную базу и удаляет её.

`make lint` запускает golangci-lint с конфигом `.golangci.yml`: включены все линтеры
(в том числе `gosec`, `revive`, `errcheck`, `staticcheck`, `mnd`, `err113`) и все форматтеры,
кроме явно перечисленных в конфиге исключений. Результат: 0 issues. Линтеры чистые, ура!

## API

| Метод | Путь | Назначение | Успех |
|-------|------|------------|-------|
| GET   | `/health` | Проверка доступности | 200 |
| POST  | `/api/v1/orders` | Создание заказа | 201 |
| GET   | `/api/v1/orders` | Список заказов | 200 |
| GET   | `/api/v1/orders/{id}` | Получение заказа | 200 |
| PATCH | `/api/v1/orders/{id}/status` | Изменение статуса | 200 |
| GET   | `/api/v1/orders/{id}/history` | История статусов | 200 |

```bash
curl -s -X POST localhost:8080/api/v1/orders -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":1,"price":500000}]}'
```

## Бизнес-правила

* Позиций хотя бы одна, название не пустое, `quantity > 0`, `price > 0`. Цены в копейках.
* `total_price = Σ price * quantity`.
* Новый заказ `new`. Переходы: `new => processing`, `new => cancelled`, `processing => completed`, `processing => cancelled`. `completed` и `cancelled` конечные.
* Каждая успешная смена статуса добавляется в историю.

## Ошибки

Формат: `{"error": "...", "code": "..."}`. Внутренние детали клиенту не возвращаются.

| HTTP | Когда |
|------|-------|
| 400 | Некорректный JSON, невалидные данные, `id` не в формате UUID |
| 404 | Заказ не найден, неизвестный маршрут |
| 405 | Метод не поддерживается маршрутом |
| 409 | Недопустимый переход статуса, заказ с таким `id` уже существует |
| 500 | Внутренняя ошибка |

## База данных

* Таблицы: `orders`, `order_items`, `order_status_history` (связи 1:N, `ON DELETE CASCADE`), CHECK-ограничения и индексы под запросы.
* Миграции: goose, `migrations/`, применяются при старте.
* Создание заказа и смена статуса в транзакциях; смена статуса блокирует строку заказа (`SELECT ... FOR UPDATE`).

## Архитектура

`handler => service => repository => PostgreSQL`. Зависимости передаются через конструкторы, репозиторий описан интерфейсом. Контекст запроса доходит до запросов к БД. По `SIGINT`/`SIGTERM` сервер дожидается активных запросов и закрывает соединения с базой.

## Исправления по ревью

Все замечания к текущему контролю учтены:

* добавлен `.env.example`;
* `id` не в формате UUID возвращает `400`, а не `404`;
* в OpenAPI описаны ответы `404` (неизвестный маршрут), `405` и `409`;
* ошибка "заказ уже существует" отдаёт `409` с кодом `ORDER_ALREADY_EXISTS`; недостижимая ветка в маппинге ошибок удалена;
* убран дублирующий DTO `ItemRequest`: запрос разбирается прямо в модель `order.Item`;
* у пакета `internal/order` появились свои тесты;
* `make cover-all` считает покрытие по всему проекту, а не только сервисного слоя;
* независимые тесты запускаются параллельно (`t.Parallel()`), проверено с `-race`.