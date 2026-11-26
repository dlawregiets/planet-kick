BIN := planetkick
ADDR ?= :8080
SEED ?= 1

.PHONY: run build test race vet fmt check js clean

# make            start the server (http://localhost:8080)
# make ADDR=:9000 SEED=42
run:
	go run . -addr $(ADDR) -seed $(SEED)

build:
	go build -o $(BIN) .

test:
	go test ./...

# the hub locks around the tick and every client has goroutines: this is the
# target that would catch a bad one
race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	go vet ./...
	go test ./...
	@$(MAKE) --no-print-directory js

js:
	@if command -v node >/dev/null; then for f in web/src/*.js; do node --check $$f || exit 1; done; echo "js ok"; \
	else echo "node not found, skipping js check"; fi

clean:
	rm -f $(BIN)
