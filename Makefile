GO ?= go
GOTOOLCHAIN ?= local
GOCACHE ?= /tmp/relayim-go-cache
COMPOSE_FILE ?= deploy/compose/docker-compose.yml
GO_FILES := $(shell find . -type f -name '*.go' -not -path './.git/*')

.PHONY: fmt tidy verify test test-race vet check compose-config migrate run-gateway run-user run-user-rpc run-realtime run-message-worker run-offline run-redpacket e2e-phase4 e2e-phase5 e2e-phase6 e2e-phase7 e2e-phase8 tools generate generate-api generate-rpc generate-model

TOOLS_DIR ?= $(CURDIR)/.tools

fmt:
	gofmt -w $(GO_FILES)

tidy:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) mod tidy

verify:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) mod verify

test:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) test ./...

test-race:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) test -race ./common/... ./service/message/... ./service/offline/... ./service/realtime/... ./service/redpacket/... ./service/user/...

vet:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) vet ./...

compose-config:
	docker compose --env-file .env -f $(COMPOSE_FILE) config --quiet

migrate:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-migrate -dir migrations

run-gateway:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-gateway

run-user:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-user-api

run-user-rpc:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-user-rpc

run-realtime:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-realtime

e2e-phase4:
	./scripts/e2e_phase4.sh

e2e-phase5:
	./scripts/e2e_phase5.sh

tools:
	./scripts/install-generation-tools.sh $(TOOLS_DIR)

generate: tools
	TOOLS_DIR=$(TOOLS_DIR) ./scripts/generate.sh all

generate-api: tools
	TOOLS_DIR=$(TOOLS_DIR) ./scripts/generate.sh api

generate-rpc: tools
	TOOLS_DIR=$(TOOLS_DIR) ./scripts/generate.sh rpc

generate-model: tools
	TOOLS_DIR=$(TOOLS_DIR) ./scripts/generate.sh model

check: fmt tidy verify test vet
	git diff --check

run-message-worker:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-message-worker

e2e-phase6:
	./scripts/e2e_phase6.sh

run-offline:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-offline

e2e-phase7:
	./scripts/e2e_phase7.sh

run-redpacket:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-redpacket

e2e-phase8:
	./scripts/e2e_phase8.sh
