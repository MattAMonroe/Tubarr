BINARY := tubarr

.PHONY: all build client server test lint fmt dev dev-server dev-client docker clean

all: build

## build: frontend + backend
build: client server

## client: build the React app into react-client/dist
client:
	cd react-client && npm install --no-audit --no-fund && npm run build

## server: build the Go binary with the embedded frontend
server:
	@if [ -d react-client/dist ]; then cp -r react-client/dist/. internal/web/dist/; fi
	go build -o $(BINARY) ./cmd/tubarr

## test: run all Go tests; race detector on the worker package
test:
	go test ./... -count=1
	go test -race -count=1 ./internal/worker/...

## lint: go vet + gofmt check + golangci-lint (skipped when not installed)
lint: vet fmtcheck
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "note: golangci-lint not installed; skipping"; \
	fi

vet:
	go vet ./...

fmtcheck:
	@out=$$(gofmt -l cmd internal); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

## fmt: rewrite gofmt
fmt:
	gofmt -w cmd internal

## dev: backend on :8080 plus Vite dev server on :5173
dev:
	@trap 'kill 0' INT TERM; \
	go run ./cmd/tubarr & \
	cd react-client && npm run dev

## dev-server: run the API backend on :8080
dev-server:
	go run ./cmd/tubarr

## dev-client: run Vite dev server on :5173 (proxies /api to :8080)
dev-client:
	cd react-client && npm run dev

## docker: build the container image
docker:
	docker build -t tubarr:latest .

clean:
	rm -f $(BINARY)
	rm -rf react-client/dist
