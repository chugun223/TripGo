-include .env.example
-include .env

export

.PHONY: generate generate-api generate-proto generate-mocks migrate migrate-down run dev test test-unit test-integration lint lint-fix

generate: generate-api generate-proto generate-mocks

generate-api:
	go tool oapi-codegen \
		-generate types,chi-server \
		-package api \
		-include-operation-ids createTrip,getTrip,finishTrip,health,ready,createTripPosition,listTripPositions \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml

generate-proto:
	mkdir -p bin internal/generated/tripv1 internal/generated/pushv1
	go build -o bin/protoc-gen-go google.golang.org/protobuf/cmd/protoc-gen-go
	go build -o bin/protoc-gen-go-grpc google.golang.org/grpc/cmd/protoc-gen-go-grpc
	PATH="$(CURDIR)/bin:$$PATH" protoc \
		-I contracts/proto/trip/v1 -I /usr/include -I /usr/local/include \
		--go_out=internal/generated/tripv1 --go_opt=paths=source_relative \
		--go-grpc_out=internal/generated/tripv1 --go-grpc_opt=paths=source_relative \
		contracts/proto/trip/v1/trip_service.proto
	PATH="$(CURDIR)/bin:$$PATH" protoc \
		-I contracts/proto/push/v1 -I /usr/include -I /usr/local/include \
		--go_out=internal/generated/pushv1 \
		--go_opt=paths=source_relative \
		--go_opt=Mpush.proto=github.com/chugun223/TripGo/internal/generated/pushv1 \
		--go-grpc_out=internal/generated/pushv1 \
		--go-grpc_opt=paths=source_relative \
		--go-grpc_opt=Mpush.proto=github.com/chugun223/TripGo/internal/generated/pushv1 \
		contracts/proto/push/v1/push.proto

generate-mocks:
	go generate ./internal/...

migrate:
	go tool goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down:
	go tool goose -dir migrations postgres "$(DATABASE_URL)" down

run:
	go run ./cmd/trip-service

dev: migrate
	$(MAKE) run

test:
	go test -race -cover ./...

test-unit:
	go test -race -cover ./...

test-integration:
	go test -race -count=2 -tags=integration ./...

lint:
	golangci-lint run ./...

lint-fix:
	golangci-lint fmt ./...
	golangci-lint run --fix ./...
