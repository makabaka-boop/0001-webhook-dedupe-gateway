# ---- build stage ----
FROM golang:1.22-alpine AS build

RUN apk add --no-cache gcc musl-dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 GOOS=linux go build -o /out/webhook-gateway ./cmd/server

# ---- runtime stage ----
FROM alpine:3.19

RUN addgroup -S app && adduser -S app -G app
WORKDIR /app

COPY --from=build /out/webhook-gateway /app/webhook-gateway
COPY web /app/web

RUN mkdir -p /app/data && chown -R app:app /app
USER app

ENV PORT=8080
ENV DB_PATH=/app/data/webhook.db

EXPOSE 8080

ENTRYPOINT ["/app/webhook-gateway"]
