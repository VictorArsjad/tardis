# The gate: `make check` locally and in CI (ADR-0004).
STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.10.0
COMPOSE     := docker compose -f test/compose.yaml
export REDIS_IMAGE ?= redis:7.4

.PHONY: check vet staticcheck test vuln test-integration test-up test-down certs budget

check: vet staticcheck test vuln

vet:
	go vet ./...

staticcheck:
	go run $(STATICCHECK) ./...

test:
	go test -race ./...

vuln:
	go run $(GOVULNCHECK) ./...

certs:
	test/gen-certs.sh

test-up: certs
	$(COMPOSE) up -d --wait

test-down:
	$(COMPOSE) down -v

# Ports 16379/16380/17000: the developer's own Redis on 6379 is never touched.
test-integration: test-up
	TARDIS_TEST_REDIS=127.0.0.1:16379 \
	TARDIS_TEST_REDIS_TLS=localhost:16380 \
	TARDIS_TEST_REDIS_TLS_CA=$(CURDIR)/test/certs/ca.crt \
	TARDIS_TEST_REDIS_CLUSTER=127.0.0.1:17000 \
	go test -count=1 -tags integration ./...; \
	status=$$?; $(COMPOSE) down -v; exit $$status

# Starts only the plain compose server (:16379); the budget script needs a
# Redis because tardis will not start its UI without a connection.
budget:
	$(COMPOSE) up -d --wait plain; \
	TARDIS_BUDGET_ADDR=127.0.0.1:16379 scripts/budget.sh; \
	status=$$?; $(COMPOSE) down -v; exit $$status
