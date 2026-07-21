GO ?= go
GOTOOLCHAIN ?= local
GOCACHE ?= /tmp/relayim-go-cache
COMPOSE_FILE ?= deploy/compose/docker-compose.yml
GO_FILES := $(shell find . -type f -name '*.go' -not -path './.git/*')

.PHONY: fmt tidy verify test vet check compose-config migrate

fmt:
	gofmt -w $(GO_FILES)

tidy:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) mod tidy

verify:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) mod verify

test:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) test ./...

vet:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) vet ./...

compose-config:
	docker compose --env-file .env -f $(COMPOSE_FILE) config --quiet

migrate:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-migrate -dir migrations

check: fmt tidy verify test vet
	git diff --check
