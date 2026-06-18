.PHONY: fmt test test-sqlite test-upyun test-template tidy

fmt:
	go fmt ./...

test:
	go test ./...

test-sqlite:
	go test -tags sqlite ./...

test-upyun:
	go test -tags upyun ./...

test-template:
	bash scripts/test-basic-template.sh

tidy:
	go mod tidy
