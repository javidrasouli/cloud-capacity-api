.PHONY: build run test test-e2e swagger

SWAG := go run github.com/swaggo/swag/cmd/swag@v1.16.6

build:
	go build ./...

run:
	go run ./cmd/server

test:
	go test ./...

# Requires Postgres (see README). Defaults to docker compose DSN when E2E_DATABASE_URL is unset.
test-e2e:
	go test -tags=e2e ./test/e2e/... -count=1 -timeout 5m

swagger:
	$(SWAG) init \
		--generalInfo main.go \
		--dir cmd/server,internal/delivery/http/handler,internal/delivery/http/dto \
		--output docs/swagger \
		--outputTypes go,json,yaml \
		--parseInternal

docker-up:
	docker compose up --build

docker-down:
	docker compose down -v