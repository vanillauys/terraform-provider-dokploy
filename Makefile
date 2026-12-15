# CGO is off for every target: release builds already compile with
# CGO_ENABLED=0 (.goreleaser.yml), nothing here needs cgo, and a machine
# without a C compiler otherwise gets phantom failures — a bare `go build`
# even prints the cgo error and still exits 0. Direct `go`/`golangci-lint`
# invocations outside make still need the prefix on such machines.
export CGO_ENABLED = 0

# When COVERDIR is set, every test binary writes binary coverage data to
# that directory, and `go tool covdata textfmt -i=$COVERDIR -o=coverage.out`
# merges the files into one profile. acceptance.yml sets it for the
# SonarQube Cloud analysis. The path must be absolute: each test binary
# runs in its own package directory.
ifdef COVERDIR
COVERFLAGS = -cover -coverpkg=./internal/... -args -test.gocoverdir=$(COVERDIR)
endif

default: build

build: hooks
	go build ./...

test:
	go test ./... -count=1 $(COVERFLAGS)

# ACC_PKGS selects the packages: CI splits the suite in two shards on two
# runners. ACC_PARALLEL is the number of tests that run at the same time in
# one package; only the tests that call resource.ParallelTest share it.
ACC_PKGS ?= ./internal/...
ACC_PARALLEL ?= 4

testacc:
	TF_ACC=1 go test $(ACC_PKGS) -run 'TestAcc' -v -parallel $(ACC_PARALLEL) -timeout 60m $(COVERFLAGS)

lint:
	golangci-lint run

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

acc-up:
	./acceptance/up.sh

# The Changelog guide is CHANGELOG.md behind a registry front matter. It is
# written after tfplugindocs because generate empties docs/guides/ first, and
# no template function includes a file as markdown.
docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-name dokploy
	printf -- '---\npage_title: "Changelog"\nsubcategory: ""\ndescription: |-\n  Every release of the provider, newest first. Generated from CHANGELOG.md.\n---\n\n' > docs/guides/changelog.md
	cat CHANGELOG.md >> docs/guides/changelog.md

# Point git at the version-controlled hooks in .githooks/ so every clone gets
# the gitleaks pre-commit secret scan without a manual step. Idempotent; no-op
# outside a git working copy (e.g. CI source archives). `git rev-parse
# --git-dir` (rather than `[ -d .git ]`) also works from a worktree, where
# .git is a file pointing at the real gitdir, not a directory.
hooks:
	@git rev-parse --git-dir >/dev/null 2>&1 && git config core.hooksPath .githooks || true

.PHONY: default build test testacc lint vuln acc-up docs hooks
