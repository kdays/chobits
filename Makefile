.PHONY: fmt test test-sqlite test-template tidy

fmt:
	go fmt ./...

test:
	go test ./...

test-sqlite:
	go test -tags sqlite ./...

test-template:
	bash scripts/test-basic-template.sh

tidy:
	go mod tidy
