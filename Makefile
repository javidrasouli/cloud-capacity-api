.PHONY: build run test

build:
	go build ./...

run:
	go run ./cmd/server

test:
	go test ./...

docker-up:
	docker compose up --build

docker-down:
	docker compose down -v