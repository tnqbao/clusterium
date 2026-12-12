GO ?= go
BIN_DIR ?= bin
IMAGE_TAG ?= dev
ARCH ?= $(shell $(GO) env GOARCH)
HELM_CHART ?= deploy/helm/clusterium
LDFLAGS ?= -s -w

.PHONY: all build test race vet fmt check helm proto bpf images clean

all: build

build:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/clusterium-core ./cmd/clusterium-core
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/clusterium-agent ./cmd/clusterium-agent

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	@unformatted=$$(gofmt -l .); \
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

images: build
	$(GO) run ./build -binary $(BIN_DIR)/clusterium-core -output $(BIN_DIR)/oci-core -entrypoint /clusterium-core -arch $(ARCH) -tag $(IMAGE_TAG)
	$(GO) run ./build -binary $(BIN_DIR)/clusterium-agent -output $(BIN_DIR)/oci-agent -entrypoint /clusterium-agent -arch $(ARCH) -tag $(IMAGE_TAG)

clean:
	rm -f $(BIN_DIR)/clusterium-core $(BIN_DIR)/clusterium-agent
