.PHONY: build test vet demo doctor store-cgo-free

build:
	go build -o bin/wmux ./cmd/wmux
	go -C spikes/tui build -o ../../bin/wmux-tui .

test:
	go test -race ./...
	go -C spikes/tui test -race ./...
	go -C spikes/store test -race ./...

vet:
	go vet ./...
	go -C spikes/tui vet ./...
	go -C spikes/store vet ./...

store-cgo-free:
	CGO_ENABLED=0 go -C spikes/store test ./...

demo: build
	./bin/wmux-tui

doctor: build
	./bin/wmux doctor
