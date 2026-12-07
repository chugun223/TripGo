# TripGo - лабораторная работа 4

HTTP- и gRPC-сервис для управления поездками. В лабораторной работе 4 добавлены
второй транспорт (gRPC), gRPC-гейтвей Push Service, публикация событий о
завершённых поездках и consumer команд создания поездок из Kafka.

## Запуск

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect

make migrate
make run
```

## Команды

```bash
make generate          # OpenAPI, protobuf и mock-код
make migrate           # применить миграции
make migrate-down      # откатить последнюю миграцию
make run               # запустить сервис
make test              # unit-тесты с -race и покрытием
make test-integration  # тесты с PostgreSQL и Kafka
make lint              # проверка golangci-lint
```

Для генерации protobuf нужен `protoc` (в Ubuntu/WSL:
`sudo apt install protobuf-compiler`). Плагины `protoc-gen-go` и
`protoc-gen-go-grpc` собираются из версий, закреплённых в `go.mod`, в локальный
каталог `bin/`. Команда генерации находится в `make generate-proto`.

## HTTP API

| Метод | Путь | Назначение |
|-------|------|------------|
| POST | `/api/v1/trips` | Создать поездку |
| GET | `/api/v1/trips/{tripId}` | Получить поездку |
| POST | `/api/v1/trips/{tripId}/finish` | Завершить поездку |
| GET | `/health` | Процесс жив |
| GET | `/ready` | PostgreSQL доступен |
| GET | `/api/v1/trips/{tripId}/positions` | Получить маршрут |
| POST | `/api/v1/trips/{tripId}/positions` | Сохранить координату |

## gRPC API

Сервис: `tripgo.trip.v1.TripService`, адрес из `GRPC_ADDR`.

| Метод | Назначение |
|-------|------------|
| `CreateTrip` | Создать поездку |
| `GetTrip` | Получить поездку |
| `FinishTrip` | Завершить поездку |
| `AddPosition` | Сохранить координату |
| `ListPositions` | Получить весь маршрут |
| `WatchTripPositions` | Поток координат поездки (задание со звёздочкой) |

`ListPositions` возвращает весь маршрут, как HTTP-ручка: фильтры и пагинация в
первой версии контракта не поддерживаются. `WatchTripPositions` закрывает поток
при завершении поездки, отключении клиента или остановке сервиса. У каждого
подписчика есть собственный буфер; медленный подписчик закрывается при
переполнении и не блокирует остальных.

gRPC-сервер поднимается параллельно с HTTP, использует те же usecase и
останавливается через `GracefulStop` в общем graceful shutdown. Включены
`grpc_health_v1` и reflection, поэтому работают `grpcurl` и health-check
оркестратора.

### Маппинг ошибок

| Доменная ошибка | gRPC-код |
|---|---|
| `ValidationError` | `INVALID_ARGUMENT` |
| `ErrTripNotFound` | `NOT_FOUND` |
| `ErrTripCompleted` | `FAILED_PRECONDITION` |
| `ErrDriverBusy` | `ALREADY_EXISTS` |
| прочие ошибки | `INTERNAL` |

Маппинг находится в одном месте: `internal/grpc/domainerror`.

## Архитектура

Сервис разделён на слои с однонаправленными зависимостями. Бизнес-логика не
зависит от HTTP, gRPC, Kafka, PostgreSQL и OpenTelemetry.

Основные компоненты:

- `cmd/trip-service` - точка входа и композиция приложения;
- `internal/config` - чтение и проверка конфигурации из переменных окружения;
- `internal/container` - создание и связывание зависимостей;
- `internal/domain/trip` - доменная модель, статусы, валидация и ошибки;
- `internal/model` - структуры, передаваемые между слоями;
- `internal/usecase/trip` - сценарии HTTP, gRPC и consumer'а;
- `internal/http` - HTTP-обработчики, middleware, Problem-ответы;
- `internal/grpc` - gRPC-сервер, методы, interceptor'ы, маппинг ошибок;
- `internal/repository` - доступ к PostgreSQL;
- `internal/infra/postgres` - пул и менеджер транзакций;
- `internal/infra/kafka` - producer, consumer и передача trace-контекста;
- `internal/consumer/tripcommands` - обработчик команд создания поездки;
- `internal/events` - событие `trip.completed` и декоратор завершения поездки;
- `internal/hub/positions` - подписки на координаты для streaming-метода;
- `internal/gateway/push` - gRPC-клиент Push Service;
- `internal/worker/positions` - сканер, очередь и пул воркеров;
- `internal/infra/telemetry` - OpenTelemetry и метрики;
- `internal/infra/observability` - декораторы бизнес-событий;
- `internal/generated` - код, сгенерированный по OpenAPI и protobuf.

Интерфейсы объявляются на стороне потребителя в `contract.go`. Конкретные
реализации создаются в `internal/container`. HTTP и gRPC вызывают одни и те же
usecase, поэтому бизнес-правила и доступ к репозиториям не дублируются.

## Kafka

### `trip.events.v1`

Публикует сервис при успешном завершении поездки.

- ключ: `trip_id`;
- headers: `event_type=trip.completed`, `event_id`, `content-type=application/json`;
- тело: `TripCompletedEvent` с `event_id`, `trip_id`, участниками, ценой,
  временем начала, завершения и временем формирования события.

Публикация идёт после успешного commit завершения поездки. Ошибка публикации
логируется уровнем `Error`, увеличивает
`tripgo.events.published{result="error"}`, но не откатывает поездку и не меняет
ответ клиенту. Событие может потеряться между commit'ом поездки и успешной
записью в Kafka: ретраев и outbox в этой работе нет, это решается в
лабораторной работе 5.

### `trip.commands.v1`

Читает consumer-группа `trip-service`. Сообщения кладутся вручную через
Redpanda Console.

- ключ: `driver_id`;
- топик DLQ: `trip.commands.v1.dlq`;
- consumer читает партиции независимо, внутри партиции сохраняет порядок;
- offset коммитится вручную только после успешной обработки;
- автокоммит отключён.

`command_id` и создание поездки записываются в одной транзакции через
`TxManager`. Вставка в `processed_commands` выполняется первой с
`ON CONFLICT DO NOTHING`; по числу вставленных строк отличается повтор от нового
сообщения. Внешний ключ на `trips` объявлен `DEFERRABLE INITIALLY DEFERRED`,
поэтому проверка ссылки выполняется при commit, уже после создания поездки.

Результаты обработки:

| Что произошло | Действие |
|---|---|
| `command_id` уже есть | поездка не создаётся, offset коммитится, `result=duplicate` |
| команда новая и валидная | поездка создаётся, offset коммитится, `result=ok` |
| JSON не разобрался | сообщение уезжает в DLQ, offset коммитится, `result=dlq` |
| команда не прошла валидацию | сообщение уезжает в DLQ, offset коммитится, `result=dlq` |
| ошибка обработки | сообщение уезжает в DLQ, offset коммитится, `result=dlq` |

Если не удалось опубликовать сообщение в DLQ, offset не коммитится: сообщение
будет доставлено повторно после восстановления брокера.

В DLQ сообщение уезжает как есть, с исходным ключом и телом, плюс заголовки:
`dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`,
`dlq.original_offset`, `dlq.occurred_at`.

Ретраев в этой работе нет: любое необработанное сообщение сразу уходит в DLQ.
Это учебное упрощение; в продакшене сначала нужен backoff, чтобы моргнувшая БД
не приводила к потере валидной команды.

## Push Service

В работе 3 Push Service вызывался по HTTP, в работе 4 гейтвей переведён на gRPC.
Интерфейс `pushGateway` и пул воркеров не менялись. Клиент создаётся один раз,
соединение переиспользуется, на вызов действует `PUSH_REQUEST_TIMEOUT`.
Коды `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `RESOURCE_EXHAUSTED` видны в логах и в
метрике `rpc.client.duration` по атрибуту `rpc.grpc.status_code`.

## Observability

### Логи

`log/slog`, JSON, stdout, уровень из `LOG_LEVEL`. В записях есть `trace_id` и
`span_id`, если запись сделана внутри спана. Логируются создание и завершение
поездки, старт и остановка фоновых компонентов, отправка в DLQ и ошибки
публикации.

### Трейсы

HTTP инструментируется `otelhttp`, PostgreSQL - `otelpgx`, gRPC - собственными
interceptor'ами, Kafka - producer/consumer-кодом. Контекст передаётся через W3C
TraceContext: в HTTP-заголовках, gRPC-метаданных и Kafka-заголовках. В Jaeger
один трейс связывает входящий запрос, публикацию события и обработку команды
consumer'ом.

### Метрики

- `http.server.request.duration`, `http.server.active_requests`;
- `db.client.operation.duration`;
- `tripgo.trips.created`, `tripgo.trips.completed`, `tripgo.trips.active`;
- `tripgo.positions.saved`, `tripgo.stale_checks`,
  `tripgo.position_requests`, `tripgo.position_requests.queue.size`,
  `tripgo.position_requests.workers.active`;
- `rpc.server.duration`, `rpc.client.duration`;
- `messaging.publish.duration`;
- `tripgo.events.published{event_type,result}`;
- `tripgo.commands.consumed{result}`;
- `tripgo.consumer.lag`.

## Тестирование

```bash
make test
make test-integration
make lint
```

`make test` запускает unit-тесты с `-race` и покрытием. `make test-integration`
использует PostgreSQL и Kafka из `tripgoctl environment start`; тесты создают
изолированную схему БД и удаляют её после себя. Без `DATABASE_URL` и
`BROKER_BROKERS` интеграционные тесты пропускаются.

Проверяются gRPC-методы и коды ошибок, конвертация proto ↔ домен, gRPC-гейтвей
Push Service, producer события, consumer с идемпотентностью и DLQ, streaming
`WatchTripPositions`, а также старые HTTP- и worker-тесты. В пакетах с фоновыми
компонентами (worker, consumer, hub, watch) используется `goleak`.

## Переменные окружения

| Переменная | Назначение |
|---|---|
| `HTTP_ADDR` | Адрес HTTP-сервера |
| `GRPC_ADDR` | Адрес gRPC-сервера |
| `LOG_LEVEL` | Уровень логирования |
| `SHUTDOWN_TIMEOUT` | Общий бюджет graceful shutdown |
| `DATABASE_URL` | Строка подключения к PostgreSQL |
| `DATABASE_MAX_CONNS` | Максимум соединений в пуле |
| `DATABASE_MIN_CONNS` | Минимум соединений в пуле |
| `DATABASE_MAX_CONN_LIFETIME` | Максимальное время жизни соединения |
| `DATABASE_CONNECT_TIMEOUT` | Таймаут подключения к PostgreSQL |
| `DATABASE_QUERY_TIMEOUT` | Таймаут одного запроса к PostgreSQL |
| `HTTP_READ_TIMEOUT` | Таймаут чтения HTTP-запроса |
| `HTTP_READ_HEADER_TIMEOUT` | Таймаут чтения заголовков |
| `HTTP_WRITE_TIMEOUT` | Таймаут записи HTTP-ответа |
| `HTTP_IDLE_TIMEOUT` | Таймаут простоя соединения |
| `OTEL_SERVICE_NAME` | Название сервиса |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Адрес OTLP-коллектора |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | Протокол экспорта |
| `OTEL_RESOURCE_ATTRIBUTES` | Атрибуты ресурса |
| `OTEL_TRACES_SAMPLER` | Настройка сэмплирования трейсов |
| `POSITION_CHECK_INTERVAL` | Период сканера |
| `POSITION_STALE_AFTER` | Возраст последней координаты до опроса |
| `POSITION_WORKERS` | Число воркеров |
| `POSITION_QUEUE_SIZE` | Ёмкость очереди |
| `POSITION_SCAN_BATCH_SIZE` | Размер SQL-выборки сканера |
| `PUSH_GRPC_ADDR` | Адрес Push Service по gRPC |
| `PUSH_REQUEST_TIMEOUT` | Таймаут запроса в Push Service |
| `BROKER_BROKERS` | Адреса брокеров через запятую |
| `TRIP_EVENTS_TOPIC` | Топик событий о поездках |
| `TRIP_COMMANDS_TOPIC` | Топик команд создания поездок |
| `TRIP_COMMANDS_DLQ_TOPIC` | DLQ для команд |
| `CONSUMER_GROUP` | Consumer-группа |
| `CONSUMER_PARALLELISM` | Максимум одновременно обрабатываемых партиций |
| `CONSUMER_PROCESSING_TIMEOUT` | Таймаут обработки одной команды |
| `EVENT_PUBLISH_TIMEOUT` | Таймаут публикации события |

## Решения

### С лабораторной работы №1

Выбран уровень изоляции `Read Committed`. Менеджер транзакций кладёт транзакцию
в контекст, поддерживает вложенные вызовы, откатывается при ошибке и панике.
Создание поездки атомарно пишет в `trips` и `trip_status_history`. Запрет двух
активных поездок у одного водителя держится частичным уникальным индексом
`trips_active_driver_uidx`.

### С лабораторной работы №2

Код разделён на Domain, Usecase, HTTP/GRPC, Repository и Infra. Интерфейсы
объявлены на стороне потребителя, зависимости собираются в `container`.
Доменные ошибки находятся в домене, их перевод в HTTP Problem и gRPC status
находится на транспортном слое. OpenTelemetry собирает трейсы, метрики и
структурные логи с `trace_id` и `span_id`.

### С лабораторной работы №3

Сканер по тикеру выбирает активные поездки без свежих координат, складывает их в
приоритетную очередь с дедупликацией и передаёт фиксированному пулу воркеров.
Пришедшая координата отменяет ожидающую или выполняющуюся задачу. Сохранение
координаты и обновление `last_position_at` выполняются в одной транзакции;
`GREATEST` не позволяет опоздавшей координате состарить поездку.

### С лабораторной работы №4

- gRPC и HTTP работают над одними usecase; конвертация proto домен находится
  в `internal/grpc/trip/convert`.
- Push Service переведён на gRPC без изменения интерфейса пула воркеров. HTTP
  реализация удалена, выбор транспорта не нужен.
- Переход Push Service на gRPC не потребовал изменений в `internal/usecase` и
  `internal/worker/positions`. Изменения в `internal/usecase` относятся к другим
  пунктам ЛР4: добавлен usecase обработки команд из Kafka
  (`internal/usecase/trip/command`) и общая доменная валидация создания поездки
  используется HTTP-, gRPC- и Kafka-путями.
- Consumer работает at-least-once. Идемпотентность обеспечивает таблица
  `processed_commands`; вставка команды и поездка находятся в одной транзакции.
- DLQ используется вместо бесконечных ретраев. Сообщение с ошибкой не
  блокирует партицию: после публикации в DLQ offset коммитится.
- Для сквозной трассировки W3C TraceContext передаётся в gRPC-метаданных и
  Kafka-заголовках, а не вручную в теле сообщения.
- `WatchTripPositions` использует hub с отдельным буфером на подписчика. Поток
  закрывается при завершении поездки, отключении клиента и остановке сервиса.
