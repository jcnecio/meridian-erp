APP=erp
IMAGE=meridian/erp:dev

.PHONY: run build test fmt vet docker-build compose-up compose-down compose-logs clean

run:
	go run ./cmd/erp

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/erp ./cmd/erp

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

docker-build:
	docker build -t $(IMAGE) .

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down

compose-logs:
	docker compose logs -f app

clean:
	rm -rf bin
