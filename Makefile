.DEFAULT_GOAL := help

GO ?= go
GOLANGCI_LINT ?= golangci-lint
SHELLCHECK ?= shellcheck

LAB ?=
ROUND ?=
TEST ?=
TRACK ?=
LEVEL ?=
EXAM ?=
STATUS ?=
NAME ?=
TOPIC ?=
MINUTES ?=
CHANGE_AT ?=
CATEGORY ?=
ID ?=

.PHONY: help list start up check down design design-ask people verify certs certs-check pipes lint test-tools

## help: print available targets and descriptions
help:
	@awk '/^## [a-zA-Z0-9_-]+: / {sub(/^## /, ""); idx = index($$0, ": "); printf "  %-12s %s\n", substr($$0, 1, idx - 1), substr($$0, idx + 2)}' $(MAKEFILE_LIST)

## list: list labs (optional TRACK=, LEVEL=, EXAM=, STATUS=)
list:
	@cd tools && $(GO) run ./list -labs-dir "$(CURDIR)/labs" \
		$(if $(TRACK),-track "$(TRACK)") \
		$(if $(LEVEL),-level "$(LEVEL)") \
		$(if $(EXAM),-exam "$(EXAM)") \
		$(if $(STATUS),-status "$(STATUS)")

## start: copy starter workspace and NOTES.md to work/<lab> (LAB=x)
start:
	@if [ -z "$(LAB)" ]; then echo "usage: make start LAB=<name>" >&2; exit 2; fi
	@GO="$(GO)" ./scripts/start.sh "$(LAB)"

## up: provision isolated environment for a lab (LAB=x, optional ROUND=)
up:
	@if [ -z "$(LAB)" ]; then echo "usage: make up LAB=<name>" >&2; exit 2; fi
	@GO="$(GO)" ROUND="$(ROUND)" ./scripts/up.sh "$(LAB)"

## check: run acceptance tests against work/<lab> (LAB=x, optional TEST=, ROUND=)
check:
	@if [ -z "$(LAB)" ]; then echo "usage: make check LAB=<name>" >&2; exit 2; fi
	@GO="$(GO)" TEST="$(TEST)" ROUND="$(ROUND)" ./scripts/check.sh "$(LAB)"

## down: tear down lab environment without touching work/<lab> (LAB=x)
down:
	@if [ -z "$(LAB)" ]; then echo "usage: make down LAB=<name>" >&2; exit 2; fi
	@GO="$(GO)" ./scripts/down.sh "$(LAB)"

## design: run a timed system design session (NAME=x, optional MINUTES=45, CHANGE_AT=20)
design:
	@if [ -z "$(NAME)" ]; then echo "usage: make design NAME=<slug>" >&2; exit 2; fi
	@cd tools && $(GO) run ./practice design -designs-dir "$(CURDIR)/designs" \
		-name "$(NAME)" \
		-minutes "$(if $(MINUTES),$(MINUTES),45)" \
		-change-at "$(if $(CHANGE_AT),$(CHANGE_AT),20)"

## design-ask: query interviewer facts during a design round (NAME=x TOPIC=y)
design-ask:
	@if [ -z "$(NAME)" ] || [ -z "$(TOPIC)" ]; then echo "usage: make design-ask NAME=<slug> TOPIC=<topic>" >&2; exit 2; fi
	@cd tools && $(GO) run ./practice ask -designs-dir "$(CURDIR)/designs" \
		-name "$(NAME)" -topic "$(TOPIC)"

## people: practise a timed behavioural question (optional CATEGORY=, ID=, MINUTES=3)
people:
	@cd tools && $(GO) run ./practice people -people-dir "$(CURDIR)/people" \
		$(if $(CATEGORY),-category "$(CATEGORY)") \
		$(if $(ID),-id "$(ID)") \
		-minutes "$(if $(MINUTES),$(MINUTES),3)"

## verify: verify starter fails and solution passes in isolation (LAB=x, optional ROUND=)
verify:
	@if [ -z "$(LAB)" ]; then echo "usage: make verify LAB=<name>" >&2; exit 2; fi
	@GO="$(GO)" ROUND="$(ROUND)" ./scripts/verify.sh "$(LAB)"

## certs: regenerate docs/certifications.md from docs/exams/*.yaml and labs/*/lab.yaml
certs:
	@cd tools && $(GO) run ./certgen -exams-dir "$(CURDIR)/docs/exams" -labs-dir "$(CURDIR)/labs" -out "$(CURDIR)/docs/certifications.md"

## certs-check: verify docs/certifications.md has no drift and 100% curriculum coverage
certs-check:
	@cd tools && $(GO) run ./certgen -exams-dir "$(CURDIR)/docs/exams" -labs-dir "$(CURDIR)/labs" -out "$(CURDIR)/docs/certifications.md" -check

## pipes: ban '| grep -q' pipelines in shell scripts to avoid SIGPIPE exit 141
pipes:
	@found=0; \
	for f in $$(find scripts labs -type f \( -path 'scripts/*.sh' -o -path 'labs/*/env/*.sh' -o -path 'labs/*/solution/*.sh' \) 2>/dev/null | sort); do \
		if awk '!/^[[:space:]]*#/ && /\|[[:space:]]*grep[[:space:]]+([^#]*[[:space:]])?-[A-Za-z]*q/ { printf "%s:%d:%s\n", FILENAME, FNR, $$0; bad=1 } END { exit bad }' "$$f"; then :; else found=1; fi; \
	done; \
	exit $$found

## lint: run gofmt, go vet, golangci-lint, shellcheck, and pipes checks
lint: pipes
	@gofiles=$$(find tools labs -type f -name '*.go' 2>/dev/null || true); \
	if [ -n "$$gofiles" ]; then \
		unfmt=$$(gofmt -l $$gofiles); \
		if [ -n "$$unfmt" ]; then echo "gofmt needed:"; echo "$$unfmt"; exit 1; fi; \
	fi
	@for m in $$(find tools labs -type f -name 'go.mod' 2>/dev/null | sort); do \
		dir=$$(dirname "$$m"); \
		echo "vet + golangci-lint: $$dir"; \
		(cd "$$dir" && $(GO) vet ./... && $(GOLANGCI_LINT) run --config "$(CURDIR)/.golangci.yml" ./...) || exit 1; \
	done
	@shfiles=$$(find scripts labs -type f \( -path 'scripts/*.sh' -o -path 'labs/*/env/*.sh' -o -path 'labs/*/solution/*.sh' \) 2>/dev/null | sort); \
	if [ -n "$$shfiles" ]; then $(SHELLCHECK) -S style $$shfiles; fi

## test-tools: run unit tests with race detector in tools/
test-tools:
	@cd tools && $(GO) test -race -count=1 ./...
