BINARY := tubarr

.PHONY: all build client server test lint fmt dev-server dev-client docker clean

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

## test: run all Go tests
test:
	go test ./... -count=1

## lint: go vet + gofmt check
lint: vet fmtcheck

vet:
	go vet ./...

fmtcheck:
	@out=$$(gofmt -l cmd internal); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

## fmt: rewrite gofmt
fmt:
	gofmt -w cmd internal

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
