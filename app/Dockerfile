# syntax=docker/dockerfile:1

# ---- build stage -----------------------------------------------------------
FROM golang:1.24-alpine AS build
WORKDIR /src

# Cache dependencies separately from source.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/erp ./cmd/erp

# ---- runtime stage ---------------------------------------------------------
FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
    && adduser -D -u 10001 app

COPY --from=build /out/erp /usr/local/bin/erp

USER app
EXPOSE 8080
ENV ERP_ADDR=:8080
ENTRYPOINT ["erp"]
