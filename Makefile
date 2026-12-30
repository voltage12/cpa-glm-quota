GO ?= go
.PHONY: build test race clean
build:
	mkdir -p dist
	CGO_ENABLED=1 $(GO) build -buildvcs=false -trimpath -buildmode=c-shared -o dist/glm-quota.so .
	rm -f dist/glm-quota.h
test:
	CGO_ENABLED=1 $(GO) test -buildvcs=false -count=1 ./...
	$(GO) vet -buildvcs=false ./...
race:
	CGO_ENABLED=1 $(GO) test -buildvcs=false -race -count=1 ./...
clean:
	rm -rf dist
