.PHONY: test darwin-engine macos macos-run macos-test watch

test:
	CGO_ENABLED=0 go build ./...
	CGO_ENABLED=0 go test -count=1 ./...

darwin-engine:
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -o bin/darwin-arm64/chromiumgo-engine ./cmd/chromiumgo-engine
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -o bin/darwin-amd64/chromiumgo-engine ./cmd/chromiumgo-engine

macos:
	./mac-app/bin/build

macos-run:
	./mac-app/bin/run

macos-test:
	./mac-app/bin/test

watch:
	./tools/devloop watch
