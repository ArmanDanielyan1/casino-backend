# syntax=docker/dockerfile:1

# ---- build stage: compile static binaries for the server and the seeder ----
FROM golang:1.25-alpine AS build
WORKDIR /src

# Download modules first so this layer is cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO disabled → fully static binaries that run on a bare Alpine image.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/casino-backend . \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/seed ./cmd/seed

# ---- runtime stage: tiny image with just the binaries ----
FROM alpine:3.20
# ca-certificates so outbound TLS (e.g. Stripe) works; wget (busybox) is used by
# the compose health check.
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /out/casino-backend /app/casino-backend
COPY --from=build /out/seed /app/seed
USER app
EXPOSE 8080
CMD ["/app/casino-backend"]
