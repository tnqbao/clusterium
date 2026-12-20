GO ?= go
NPM ?= npm
GO_BACKEND = $(GO) -C backend
BIN_DIR ?= bin
IMAGE_TAG ?= dev
ARCH ?= $(shell $(GO) env GOARCH)
HELM_CHART ?= deploy/helm/clusterium
LDFLAGS ?= -s -w
# CI has already run frontend-check when the Build stage starts.
FRONTEND_PREREQUISITE ?= frontend

.PHONY: all build build-core build-agent build-webui frontend frontend-install frontend-check frontend-export test race vet fmt check helm proto bpf images clean

all: build

build: build-core build-agent

build-core:
	@mkdir -p "$(BIN_DIR)"
	@bin_dir=$$(CDPATH= cd -- "$(BIN_DIR)" && pwd) || exit 1; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO_BACKEND) build -trimpath -ldflags="$(LDFLAGS)" -o "$$bin_dir/clusterium-core" ./cmd/clusterium-core

build-agent:
	@mkdir -p "$(BIN_DIR)"
	@bin_dir=$$(CDPATH= cd -- "$(BIN_DIR)" && pwd) || exit 1; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO_BACKEND) build -trimpath -ldflags="$(LDFLAGS)" -o "$$bin_dir/clusterium-agent" ./cmd/clusterium-agent

frontend: frontend-install
	$(MAKE) frontend-check
	$(MAKE) frontend-export

frontend-install:
	$(NPM) --prefix frontend ci --ignore-scripts --no-audit --no-fund

frontend-check:
	$(NPM) --prefix frontend test
	NEXT_TELEMETRY_DISABLED=1 $(NPM) --prefix frontend run typecheck

frontend-export:
	NEXT_TELEMETRY_DISABLED=1 $(NPM) --prefix frontend run build

build-webui: $(FRONTEND_PREREQUISITE)
	$(NPM) --prefix frontend run stage:embed
	@mkdir -p "$(BIN_DIR)"
	@bin_dir=$$(CDPATH= cd -- "$(BIN_DIR)" && pwd) || exit 1; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO_BACKEND) build -tags webui -trimpath -ldflags="$(LDFLAGS)" -o "$$bin_dir/clusterium-core-webui" ./cmd/clusterium-core

test:
	$(GO_BACKEND) test ./...

race:
	$(GO_BACKEND) test -race ./...

vet:
	$(GO_BACKEND) vet ./...

fmt:
	@unformatted=$$(find backend -path backend/internal/webui/dist -prune -o -name '*.go' -print0 | xargs -0 -r gofmt -l) || exit 1; \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

check: fmt vet build race

helm:
	helm lint $(HELM_CHART)
	helm template clusterium $(HELM_CHART) > /dev/null
	@if helm template clusterium $(HELM_CHART) --set-string agent.enabled=false > /dev/null 2>&1; then \
		echo "Expected rejection of a string-valued agent.enabled" >&2; exit 1; \
	fi
	helm template clusterium $(HELM_CHART) --set agent.enabled=true --set agent.captureControl.configMapName=clusterium-capture-control --show-only templates/agent-daemonset.yaml | grep -q CAPTURE_CONTROL_FILE

proto:
	cd backend && protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative api/proto/v1/telemetry.proto

bpf:
	$(GO_BACKEND) generate ./internal/capture

images: build-webui build-agent
	@bin_dir=$$(CDPATH= cd -- "$(BIN_DIR)" && pwd) || exit 1; \
	$(GO_BACKEND) run ./build -binary "$$bin_dir/clusterium-core-webui" -output "$$bin_dir/oci-core" -entrypoint /clusterium-core -arch $(ARCH) -tag $(IMAGE_TAG)
	@bin_dir=$$(CDPATH= cd -- "$(BIN_DIR)" && pwd) || exit 1; \
	$(GO_BACKEND) run ./build -binary "$$bin_dir/clusterium-agent" -output "$$bin_dir/oci-agent" -entrypoint /clusterium-agent -arch $(ARCH) -tag $(IMAGE_TAG)

clean:
	@test -n "$(BIN_DIR)" && test "$(BIN_DIR)" != /
	rm -f -- "$(BIN_DIR)/clusterium-core" "$(BIN_DIR)/clusterium-core-webui" "$(BIN_DIR)/clusterium-agent"
	@for dir in "$(BIN_DIR)/oci-core" "$(BIN_DIR)/oci-agent"; do \
		if [ -L "$$dir" ] || [ ! -f "$$dir/oci-layout" ] || [ -L "$$dir/oci-layout" ]; then continue; fi; \
		if [ -L "$$dir/blobs" ] || [ -L "$$dir/blobs/sha256" ]; then continue; fi; \
		if [ -d "$$dir/blobs/sha256" ]; then \
			find "$$dir/blobs/sha256" -maxdepth 1 -type f -regextype posix-extended -regex '.*/[0-9a-f]{64}' -delete || exit 1; \
			rmdir "$$dir/blobs/sha256" 2>/dev/null || true; \
			rmdir "$$dir/blobs" 2>/dev/null || true; \
		fi; \
		rm -f -- "$$dir/index.json" || exit 1; \
		if [ -z "$$(find "$$dir" -mindepth 1 -maxdepth 1 ! -name oci-layout -print -quit)" ]; then \
			rm -f -- "$$dir/oci-layout" || exit 1; \
			rmdir "$$dir" || exit 1; \
		fi; \
	done
