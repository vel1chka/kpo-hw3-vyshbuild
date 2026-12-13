# ВышBuild (КПО, ДЗ-3)

Учебный сервис приёма сдач. Студент загружает файл, система сохраняет его,
сразу запускает проверку «похоже ли это на собираемый проект» и отдаёт отчёт.
Преподаватель смотрит сводку по заданию.

## Запуск

```bash
docker compose up --build
```

После старта:

- API: http://localhost:8080
- Swagger UI: http://localhost:8081
- Gateway health: http://localhost:8080/health

Данные лежат в томах `store_data` и `analysis_data`, поэтому переживают
перезапуск контейнеров. Остановить всё:

```bash
docker compose down
```

Если нужно удалить и данные:

```bash
docker compose down -v
```

## Как разделена ответственность

В системе три сервиса, у каждого свой Go-модуль и свой Dockerfile.

`api-gateway` стоит снаружи. Он проверяет входные поля, включает CORS,
принимает файл, вызывает сервисы по очереди и проксирует GET-запросы.
Бизнес-логики хранения или анализа внутри него нет.

`file-storing-service` отвечает только за файлы и метаданные сдач.
Он генерирует `submission_id` и `artifact_id`, пишет байты в
`/data/store/blobs/<artifact_id>` и обновляет `/data/store/metadata.json`.
Имя файла, которое прислал пользователь, на диск в путь не попадает.
Оно хранится только как поле метаданных.

`file-analysis-service` отвечает только за проверку и отчёты. Он скачивает
байты из storing-сервиса по HTTP, прогоняет эвристику, сохраняет отчёт в
`/data/analysis/reports.json` и умеет отдавать JSON и HTML.

Схема запросов:

```text
клиент
  |
  v
api-gateway :8080
  |  POST /files    -> file-storing-service :8081 -> /data/store
  |  POST /analyze  -> file-analysis-service :8082 -> /data/analysis
```

Хранилища раздельные специально. Storing не знает про отчёты, analysis не
пишет в каталог с файлами. Общей БД нет. Из-за этого сервисы можно менять и
перезапускать по отдельности, а анализ получает файл только через HTTP по
`artifact_id`.

## Сценарий сдачи по шагам

1. Клиент отправляет `POST /submissions` на gateway с полями `student_name`,
   `assignment_id` и файлом `file`.
2. Gateway проверяет поля и размер файла. Файл на 0 байт не отклоняется.
3. Gateway синхронно вызывает `POST /files` у file-storing-service.
4. Storing сохраняет файл, пишет метаданные и возвращает `submission_id`,
   `artifact_id` и остальные поля сдачи.
5. Gateway синхронно вызывает `POST /analyze` у file-analysis-service и
   передаёт туда метаданные сдачи.
6. Analysis скачивает файл через `GET /files/{artifact_id}/content` из
   storing-сервиса, прогоняет проверки и сохраняет отчёт.
7. Gateway отвечает `201 Created`:

```json
{
  "submission": { "submission_id": "...", "artifact_id": "..." },
  "report": { "report_id": "...", "status": "SUCCESS", "passed": true },
  "report_view_url": "/reports/<report_id>/view"
}
```

## Если сервис упал

У всех HTTP-клиентов таймаут 5 секунд. Gateway не отдаёт голый 500 и не
молчит, а возвращает JSON с полями `error`, `service` и `message`.

Если недоступен file-storing-service, сдача не началась. Ответ будет `503`:

```json
{
  "error": "service_unavailable",
  "service": "file-storing-service",
  "message": "сервис хранения файлов временно недоступен"
}
```

Если файл уже сохранился, а file-analysis-service недоступен, gateway
добавляет идентификаторы, чтобы файл не потерялся:

```json
{
  "error": "service_unavailable",
  "service": "file-analysis-service",
  "message": "сервис анализа временно недоступен",
  "submission_id": "...",
  "artifact_id": "..."
}
```

GET-ручки при недоступности нужного сервиса тоже отвечают `503` в таком же
формате.

Проверить это можно так. Сначала поднять систему, потом остановить сервис:

```bash
docker compose stop file-storing-service
curl -i -X POST http://localhost:8080/submissions \
  -F "student_name=Иван" \
  -F "assignment_id=dz-1" \
  -F "file=@main.go"
docker compose start file-storing-service

docker compose stop file-analysis-service
curl -i -X POST http://localhost:8080/submissions \
  -F "student_name=Иван" \
  -F "assignment_id=dz-1" \
  -F "file=@main.go"
docker compose start file-analysis-service
```

## Проверка на сборку

Настоящую компиляцию я не запускал. Это опасно для произвольного кода и
сильно усложняет контейнер. Вместо неё используется эвристика по структуре.

Что проверяется:

- размер файла больше 0 байт;
- для zip: архив открывается, служебный мусор (`__MACOSX/`, `.DS_Store`)
  отбрасывается, после этого остаётся хотя бы один файл исходного кода;
- для zip: есть файл сборки (`go.mod`, `Makefile`, `Dockerfile`,
  `package.json` и похожие) или точка входа (`main.*`, `app.*`, `index.*`),
  либо в исходнике встречается `func main`, `int main`,
  `if __name__ == "__main__"` или `public static void main`;
- для одиночного исходника: файл валидный UTF-8 и после удаления пробелов
  содержит код;
- для `.txt`, `.md`, картинок и прочих форматов сразу `FAILED`, потому что
  это не исходник и не архив проекта.

Каждая проверка попадает в массив `checks`, а в `logs` пишутся строки с
префиксами `[INFO]`, `[OK]` и `[FAIL]`. Пустой файл получает красный отчёт
`FAILED`, архив из одного README тоже.

## Примеры curl

Проверка состояния:

```bash
curl http://localhost:8080/health
```

Успешная сдача. В текущем каталоге должен быть файл `main.go`:

```bash
curl -X POST http://localhost:8080/submissions \
  -F "student_name=Иван" \
  -F "assignment_id=dz-1" \
  -F "file=@main.go"
```

Пустой файл. Его сохранят и вернут отчёт `FAILED`:

```bash
touch empty.go
curl -X POST http://localhost:8080/submissions \
  -F "student_name=Иван" \
  -F "assignment_id=dz-1" \
  -F "file=@empty.go"
```

Сводка по заданию:

```bash
curl http://localhost:8080/assignments/dz-1/reports
```

HTML-страницы открываются в браузере:

```text
http://localhost:8080/reports/<report_id>/view
http://localhost:8080/assignments/dz-1/reports/view
```

## Swagger и Postman

Swagger UI поднимается вместе с остальными сервисами на
http://localhost:8081 и читает `docs/openapi.yaml`. В спецификации есть все
публичные ручки gateway, включая `POST /submissions` с `multipart/form-data`
и ответы `200`, `201`, `400`, `404`, `503`.

Коллекция Postman лежит в `docs/postman_collection.json`. Её нужно
импортировать, выставить `baseUrl=http://localhost:8080` (он уже стоит по
умолчанию) и выполнить запрос «Сдать работу». Тест сохранит `artifactId`,
`reportId` и `assignmentId` в переменные коллекции, остальные запросы
подхватят их сами.

## Тесты

```bash
cd file-storing-service && go test ./...
cd ../file-analysis-service && go test ./...
cd ../api-gateway && go test ./...
```

В analysis проверяются валидный go-zip, пустой файл, битый zip, zip из
одного README, одиночный `.go`, пустая сводка. В storing проверяются
сохранение нулевого файла, чтение метаданных и контента, ответы 404. В
gateway проверяется полный сценарий через `httptest.Server`, ошибки 400 и
два варианта 503.

## Структура

```text
.
├── docker-compose.yml
├── docs/
│   ├── openapi.yaml
│   └── postman_collection.json
├── api-gateway/
├── file-storing-service/
└── file-analysis-service/
```

## Роль ИИ

Идею нарезки на три сервиса, контракты запросов и правила проверки я
сформулировал сам. ИИ помог быстро накидать шаблонный HTTP-код, Dockerfile,
спецификацию OpenAPI и тесты. После этого я сам прогнал все тесты, поправил
недочёты и проверил сценарии с остановкой сервисов.
