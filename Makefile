GO ?= go
BIN := bin/orchestrar
PKG := ./cmd/orchestrar

.PHONY: build test lint check sync bench-hook validate-plugin clean

build:
	CGO_ENABLED=0 $(GO) build -o $(BIN) $(PKG)

test:
	$(GO) test -count=1 ./...

lint:
	$(GO) vet ./...
	@test -z "$$(gofmt -l cmd internal)" || (echo "Unformatted files:"; gofmt -l cmd internal; exit 1)

check: build
	./$(BIN) check ./...

sync: build
	./$(BIN) sync

bench-hook: build
	@python3 -c 'import subprocess, time; p = """{"conversationId":"bench","stepIdx":1,"toolCall":{"id":"t1","name":"run_command","args":{"CommandLine":"git status"}}}"""; ts = []; [ts.append((lambda t0: (subprocess.run(["./bin/orchestrar","hook","--pre"], input=p, text=True, capture_output=True, check=True), (time.perf_counter()-t0)*1000)[1])(time.perf_counter())) for _ in range(5)]; ts.sort(); print(f"min={ts[0]:.2f}ms med={ts[2]:.2f}ms max={ts[-1]:.2f}ms")'

validate-plugin:
	agy plugin validate . --strict --json

clean:
	rm -f $(BIN)
