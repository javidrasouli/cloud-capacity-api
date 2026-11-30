FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -mod=readonly -o /out/server ./cmd/server

FROM migrate/migrate:v4.19.1 AS migration-cli

FROM postgres:16-alpine AS migration
WORKDIR /app
COPY --from=migration-cli /usr/local/bin/migrate /usr/local/bin/migrate
COPY migrations ./migrations
COPY scripts/migrate.sh ./scripts/migrate.sh
RUN chmod +x ./scripts/migrate.sh
ENTRYPOINT ["/app/scripts/migrate.sh"]
CMD ["up"]

FROM alpine:3.22 AS runtime
RUN apk add --no-cache ca-certificates wget
COPY --from=build /out/server /usr/local/bin/server
USER nobody
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=5 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["server"]
