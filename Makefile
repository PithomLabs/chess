APP := simple-chess

.PHONY: build run test race vet fmt check ui-check clean

build:
	go build -o $(APP) ./cmd/simple-chess

run: build
	./$(APP)

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

check: vet test race

# Usage: make ui-check URL=http://127.0.0.1:8080
ui-check:
	node scripts/ui-check.mjs $(URL) ui-check.png

clean:
	rm -f $(APP) ui-check.png
