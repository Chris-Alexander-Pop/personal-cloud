.PHONY: build-pc install-pc test-pc test-tunnel test-render test-storage test

build-pc:
	cd cli && go build -o ../bin/pc ./cmd/pc

install-pc: build-pc
	install -m 755 bin/pc $(HOME)/.local/bin/pc

test-pc:
	cd cli && go test ./...

test-tunnel:
	bash scripts/render-cloudflared-test.sh

test-render:
	bash scripts/render-app-test.sh

test-storage:
	bash scripts/storage-buckets-test.sh

test: test-pc test-tunnel test-render test-storage
