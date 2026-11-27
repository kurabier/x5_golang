# API documentation

* `openapi.yaml` — спецификация OpenAPI 3.0 для всех обязательных маршрутов:
  параметры, тела запросов, успешные ответы, ошибки и HTTP-коды.
* `swagger.html` — страница Swagger UI (ассеты подгружаются с unpkg CDN).
* `docs.go` — встраивает оба файла в бинарник через `go:embed` и отдаёт их:
  * `GET /swagger/` — Swagger UI;
  * `GET /swagger/openapi.yaml` — спецификация.

При изменении API обновляйте `openapi.yaml` — тест `TestSwagger` проверяет,
что спецификация отдаётся сервером.
