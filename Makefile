BINARY  := kubectl-topo
PREFIX  ?= /usr/local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed "s/^v//" || echo dev)
IMAGE   ?= ghcr.io/spro1/kubectl-topo
PKGS    := ./cmd/... ./pkg/... ./hack/...

.PHONY: build install uninstall test lint vuln chart image clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/$(BINARY) ./cmd/kubectl-topo

install: build
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 0755 bin/$(BINARY) $(DESTDIR)$(PREFIX)/bin/$(BINARY)

uninstall:
	rm -f $(DESTDIR)$(PREFIX)/bin/$(BINARY)

test:
	go vet $(PKGS)
	go test $(PKGS)

lint:
	@test -z "$$(gofmt -l cmd pkg)" || (gofmt -l cmd pkg; exit 1)

# Fails on any known vulnerability reachable from our code (Go stdlib included) and in the built binary.
vuln: build
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 $(PKGS)
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -mode=binary bin/$(BINARY)

# Helm chart: lint, render, and keep its RBAC identical to deploy/rbac.
chart:
	helm lint deploy/helm/kubectl-topo
	helm template x deploy/helm/kubectl-topo --show-only templates/rbac.yaml | go run ./hack/rbacsync

# Container image (docker or podman).
image:
	$(or $(CONTAINER),$(shell command -v docker || command -v podman)) build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

clean:
	rm -rf bin
