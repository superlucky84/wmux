.PHONY: build test vet demo doctor

build:
	go build -o bin/wmux ./cmd/wmux
	go -C spikes/tui build -o ../../bin/wmux-tui .

test:
	go test -race ./...
	go -C spikes/tui test -race ./...

vet:
	go vet ./...
	go -C spikes/tui vet ./...

demo: build
	./bin/wmux-tui

doctor: build
	./bin/wmux doctor
