GO ?= go
NPM ?= npm
BIN_DIR ?= bin
FRONTEND_DIR ?= frontend
IMAGE_TAG ?= dev
ARCH ?= $(shell $(GO) env GOARCH)
HELM_CHART ?= deploy/helm/clusterium
LDFLAGS ?= -s -w

.PHONY: all build build-core build-agent build-webui frontend test race vet fmt check helm proto bpf images clean

all: build

build: build-core build-agent

build-core:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/clusterium-core ./cmd/clusterium-core

build-agent:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/clusterium-agent ./cmd/clusterium-agent

frontend:
	$(NPM) --prefix $(FRONTEND_DIR) ci --no-audit --no-fund
	$(NPM) --prefix $(FRONTEND_DIR) test
	$(NPM) --prefix $(FRONTEND_DIR) run typecheck
	NEXT_TELEMETRY_DISABLED=1 $(NPM) --prefix $(FRONTEND_DIR) run build

build-webui: frontend build-agent
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -tags webui -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/clusterium-core ./cmd/clusterium-core

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	@unformatted=$$(find . -path ./$(FRONTEND_DIR)/node_modules -prune -o -path ./$(FRONTEND_DIR)/out -prune -o -path ./$(FRONTEND_DIR)/.next -prune -o -path ./.git -prune -o -name '*.go' -print0 | xargs -0 -r gofmt -l); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

check: fmt vet build race

helm:
	helm lint $(HELM_CHART)
	helm template clusterium $(HELM_CHART) > /dev/null

proto:
	protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative api/proto/v1/telemetry.proto

bpf:
	$(GO) generate ./internal/capture

images: build-webui
	$(GO) run ./build -binary $(BIN_DIR)/clusterium-core -output $(BIN_DIR)/oci-core -entrypoint /clusterium-core -arch $(ARCH) -tag $(IMAGE_TAG)
	$(GO) run ./build -binary $(BIN_DIR)/clusterium-agent -output $(BIN_DIR)/oci-agent -entrypoint /clusterium-agent -arch $(ARCH) -tag $(IMAGE_TAG)

clean:
	rm -f $(BIN_DIR)/clusterium-core $(BIN_DIR)/clusterium-agent
