.PHONY: build notifier test vet demo doctor store-cgo-free

build:
	go build -o bin/wmux ./cmd/wmux
	go build -tags duo -o bin/wmux-duo ./cmd/wmux-duo
	go -C spikes/tui build -o ../../bin/wmux-tui .

# bin/wmux-notifier.app: a development bin/wmux finds it next to itself (needs Xcode's swiftc).
notifier:
	scripts/build-notifier.sh bin

test:
	go test -race ./...
	go test -race -tags duo ./cmd/wmux-duo ./internal/daemon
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
