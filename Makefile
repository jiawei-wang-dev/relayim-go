GO ?= go
GOTOOLCHAIN ?= local
GOCACHE ?= /tmp/relayim-go-cache
COMPOSE_FILE ?= deploy/compose/docker-compose.yml
COMPOSE_ENV_FILE ?= .env
COMPOSE_PROJECT_NAME ?= relayim
GO_FILES := $(shell find . -type f -name '*.go' -not -path './.git/*')

.PHONY: bootstrap fmt tidy verify test test-race vet check compose-config compose-up compose-down compose-reset logs health observability-up observability-down observability-health observability-smoke clean migrate run-gateway run-user run-user-rpc run-realtime run-message-worker run-offline run-redpacket replay-redpacket-outbox e2e e2e-phase4 e2e-phase5 e2e-phase6 e2e-phase7 e2e-phase8 tools generate generate-api generate-rpc generate-model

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
	docker compose --project-name $(COMPOSE_PROJECT_NAME) --env-file $(COMPOSE_ENV_FILE) -f $(COMPOSE_FILE) config --quiet

bootstrap:
	./scripts/compose.sh bootstrap $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

compose-up:
	./scripts/compose.sh up $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

compose-down:
	./scripts/compose.sh down $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

compose-reset:
	./scripts/compose.sh reset $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

logs:
	./scripts/compose.sh logs $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

health:
	./scripts/compose.sh health $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

observability-up:
	./scripts/observability.sh up $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

observability-down:
	./scripts/observability.sh down $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

observability-health:
	./scripts/observability.sh health $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

observability-smoke:
	./scripts/observability-smoke.sh $(COMPOSE_ENV_FILE) $(COMPOSE_PROJECT_NAME)

e2e:
	./scripts/e2e_full.sh

clean:
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) clean -testcache
	rm -f coverage.out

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

replay-redpacket-outbox:
	test -n "$(EVENT_ID)" && test -n "$(OPERATOR)"
	GOTOOLCHAIN=$(GOTOOLCHAIN) GOCACHE=$(GOCACHE) $(GO) run ./cmd/relayim-redpacket-outbox-replay -event-id "$(EVENT_ID)" -operator "$(OPERATOR)"

e2e-phase8:
	./scripts/e2e_phase8.sh
