# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Authors of Myriplane

# Basic configuration
NAME = myriplane

CTL_NAME = myrictl
VERSION = $(shell git describe --tags --always 2>/dev/null || git branch --show-current)
# Package version excludes branch names, uses only tags or commit hash
PKG_VERSION = $(shell git describe --tags --always 2>/dev/null || echo "dev")

# Build mode configuration: debug or release
MODE ?= debug

# Build tags
TAGS ?=

# Conditional debug flags based on build mode
ifeq ($(MODE),debug)
LDFLAGS = -ldflags "-X 'github.com/myriplane/config.Version=$(VERSION)-DEBUG' -X 'main.Version=$(VERSION)-DEBUG' -X 'main.BuildTime=$(shell date '+%Y-%m-%d_%H:%M:%S')' -X 'main.GitCommit=$(shell git rev-parse --short HEAD)' -X 'main.GitBranch=$(shell git rev-parse --abbrev-ref HEAD)' -X 'main.GitState=$(shell if git diff --quiet; then echo clean; else echo dirty; fi)'"
else
LDFLAGS = -gcflags '-N -l' -ldflags "-X 'github.com/myriplane/config.Version=$(VERSION)' -X 'main.Version=$(VERSION)' -X 'main.BuildTime=$(shell date -u '+%Y-%m-%d_%H:%M:%S')' -X 'main.GitCommit=$(shell git rev-parse --short HEAD)' -X 'main.GitBranch=$(shell git rev-parse --abbrev-ref HEAD)' -X 'main.GitState=$(shell if git diff --quiet; then echo clean; else echo dirty; fi)'"
endif

# Conditional inclusion of TAGS in the build command
ifeq ($(strip $(TAGS)),)
TAGOPT =
else
TAGOPT = -tags "$(TAGS)"
endif

# Platforms
PLATFORMS = darwin/amd64 linux/amd64 \
            darwin/arm64 linux/arm64
# PLATFORMS = darwin/amd64 linux/amd64 windows/amd64 \
#             darwin/arm64 linux/arm64 windows/arm64 \
#             freebsd/amd64 freebsd/arm64 freebsd/riscv64 \
#             openbsd/amd64 openbsd/arm64 openbsd/riscv64 \
#             linux/386 windows/386 freebsd/386 openbsd/386
TEMP = $(subst /, ,$@)
OS = $(word 1, $(TEMP))
ARCH = $(word 2, $(TEMP))

# Save original GOOS and GOARCH
ORIG_GOOS := $(shell go env GOOS)
ORIG_GOARCH := $(shell go env GOARCH)

# Extract GOPATH
GOPATH := $(shell go env GOPATH)

DOCSOUTPUT = docs/openapiv3

# Go parameters
GO = go
GOCMD = $(GO) build $(LDFLAGS) $(DEBUGFLAGS) $(TAGOPT)

PROTOBUF_FOLDERS = protoext/myriplane/auth \
                   pkg/server/authware/proto \
                   pkg/apispec/v1/cluster \
				   pkg/apispec/v1/network \
				   pkg/apispec/v1/metadeployment \
				   pkg/apispec/v1/status \
				   pkg/apispec/v1/auth \
				   pkg/apispec/v1/common \
				   pkg/apispec/v1/tenant \
				   pkg/apispec/v1/object \
				   pkg/apispec/v1/vc \
				   pkg/apispec/v1/agent \
				   pkg/apispec/v1/federation \
				   pkg/apispec/v1/version \
				   pkg/server/registry \
				   pkg/internalapispec/v1/agentctl \
				   pkg/apiobjects/v1 \
				   pkg/queue/apireq \
				   cmd/testetcd/examplepb \
				   pkg/plugin/exampleplugin/proto

# Load external versions
include external-versions.env
export

# Targets
.PHONY: all clean $(PLATFORMS) local generate preprocess protobuf capn-clone build-containers build-containers-local save-and-ingest-containers package-local package-all package-platforms build-everything build-plugins

all: preprocess generate local $(PLATFORMS)

build-all-packages: all build-containers-local package-platforms
	@echo ""
	@echo "=========================================="
	@echo "Build complete! All artifacts created:"
	@echo "=========================================="
	@echo "Binaries:"
	@ls -lh $(NAME) $(CTL_NAME) $(NAME)-*-* $(CTL_NAME)-*-* 2>/dev/null | grep -v tar.gz | awk '{print "  " $$9 " (" $$5 ")"}'
	@echo ""
	@echo "Docker Images:"
	@docker images --filter "reference=vc-manager:latest" --filter "reference=vc-syncer:latest" --filter "reference=vn-agent:latest" --filter "reference=myriagent:latest" --format "  {{.Repository}}:{{.Tag}} ({{.Size}})" 2>/dev/null || echo "  (none loaded)"
	@echo ""
	@echo "Registry Data:"
	@du -sh $(BUILD_OUTPUT_REGISTRY_DATA) 2>/dev/null | awk '{print "  " $$2 " (" $$1 ")"}'
	@echo ""
	@echo "Hooks:"
	@if [ -d hooks ]; then \
		find hooks -type f | wc -l | awk '{print "  " $$1 " hook files in hooks/"}'; \
	else \
		echo "  (no hooks directory)"; \
	fi
	@echo ""
	@echo "Distribution Packages:"
	@ls -lh $(NAME)-*.tar.gz 2>/dev/null | awk '{print "  " $$9 " (" $$5 ")"}'
	@echo "=========================================="

# Define the protobuf target
PROTOBUF_SRCS = $(wildcard $(foreach dir, $(PROTOBUF_FOLDERS), $(dir)/*.proto))
PROTOBUF_OUTS = $(PROTOBUF_SRCS:.proto=.pb.go)

protobuf: $(PROTOBUF_OUTS)

# #	--openapiv2_out . --openapiv2_opt logtostderr=true \

%.pb.go: %.proto
	@echo "Compiling protobuf-go file $<..."
	@protoc -I . -I ./protoext --go_out=. --go_opt=paths=source_relative --go-grpc_out=.  \
	--experimental_allow_proto3_optional \
	--grpc-gateway_out=logtostderr=true,paths=source_relative:. \
	--go-grpc_opt=paths=source_relative $<
	@protoc -I /usr/local/include -I . -I ./protoext \
	--gotag_out=. --gotag_opt=paths=source_relative $<

# --grpc-gateway_opt generate_unbound_methods=true

preprocess: protobuf
	@echo "Running preprocessing steps..."
	@PATH=$$PATH:$(GOPATH)/bin $(GO) generate ./...

generate: preprocess
	@echo "Running go generate..."
	@PATH=$$PATH:$(GOPATH)/bin $(GO) generate ./...

tests: generate
	@echo "Running tests..."
	@HELLOEXIT=0 $(GO) test -v ./...

setcap: local
	@echo "Setting capabilities for myriplane..."
	@sudo setcap 'CAP_NET_BIND_SERVICE+ep' $(NAME)

build-plugins: generate
	@echo "Building plugins..."
	@mkdir -p plugins/exec/exampleplugin
	@cd pkg/plugin/exampleplugin/pluginmain && $(GOCMD) -o ../../../../plugins/exec/exampleplugin/exampleplugin .
	@echo "Plugin binaries built in plugins/exec/"

local: generate build-plugins
	@echo "Building for local system in '$(MODE)' mode with tags: $(TAGS)"
	@cd cmd/myriplane && $(GOCMD) -o ../../$(NAME) .

	@cd cmd/myrictl && $(GOCMD) -o ../../$(CTL_NAME) .

$(PLATFORMS): generate
	@echo "Building for GOOS=$(OS) and GOARCH=$(ARCH) with tags: $(TAGS)"
	@cd cmd/myriplane && GOOS=$(OS) GOARCH=$(ARCH) $(GOCMD) -o '../../$(NAME)-$(OS)-$(ARCH)' .
	@cd cmd/myrictl && GOOS=$(OS) GOARCH=$(ARCH) $(GOCMD) -o '../../$(CTL_NAME)-$(OS)-$(ARCH)' .

clean:
	rm -f $(NAME)* $(CTL_NAME)* $(PROTOBUF_OUTS)
	rm -rf $(DOCSOUTPUT)/*
	rm -rf $(BUILD_OUTPUT_REGISTRY_DATA)
	rm -rf plugins/exec/*/
	rm -f vc-manager-latest.tar vc-syncer-latest.tar vn-agent-latest.tar myriagent-latest.tar
	rm -f $(NAME)-*.tar.gz
	@echo "Removing Docker images..."
	@docker rmi -f vc-manager:latest 2>/dev/null || true
	@docker rmi -f vc-syncer:latest 2>/dev/null || true
	@docker rmi -f vn-agent:latest 2>/dev/null || true
	@docker rmi -f myriagent:latest 2>/dev/null || true

# Cluster API Provider Nested targets
capn-clone:
	@echo "Checking for cluster-api-provider-nested at $(CLUSTER_API_PROVIDER_NESTED_PATH)..."
	@echo "NOTE: set CAPN_FORCE_RESET=1 to hard reset+clean the existing CAPN checkout for fully reproducible builds."
	@if [ ! -d "$(CLUSTER_API_PROVIDER_NESTED_PATH)" ]; then \
		echo "Directory not found. Cloning $(CLUSTER_API_PROVIDER_NESTED_URL)..."; \
		mkdir -p "$(shell dirname $(CLUSTER_API_PROVIDER_NESTED_PATH))"; \
		git clone $(CLUSTER_API_PROVIDER_NESTED_URL) $(CLUSTER_API_PROVIDER_NESTED_PATH); \
		cd $(CLUSTER_API_PROVIDER_NESTED_PATH) && \
		if [ -n "$(CLUSTER_API_PROVIDER_NESTED_TAG)" ]; then \
			echo "Checking out tag $(CLUSTER_API_PROVIDER_NESTED_TAG)..."; \
			git checkout $(CLUSTER_API_PROVIDER_NESTED_TAG); \
		else \
			echo "Checking out branch $(CLUSTER_API_PROVIDER_NESTED_BRANCH)..."; \
			git checkout $(CLUSTER_API_PROVIDER_NESTED_BRANCH); \
		fi; \
	else \
		echo "Directory exists, updating existing repository at $(CLUSTER_API_PROVIDER_NESTED_PATH)"; \
		cd $(CLUSTER_API_PROVIDER_NESTED_PATH) && \
		if [ ! -d .git ]; then \
			echo "Error: $(CLUSTER_API_PROVIDER_NESTED_PATH) exists but is not a git repository (.git missing)"; \
			exit 1; \
		fi; \
		if ! git diff --quiet || ! git diff --cached --quiet; then \
			echo "Warning: CAPN repo has local changes. Skipping auto checkout/update. Clean or stash changes, or set CAPN_FORCE_RESET=1."; \
			exit 0; \
		fi; \
		echo "Fetching latest refs from origin..."; \
		git fetch --prune origin || echo "Warning: git fetch failed (likely auth). Continuing with existing local refs."; \
		if [ "$(CAPN_FORCE_RESET)" = "1" ]; then \
			echo "CAPN_FORCE_RESET=1: hard resetting and cleaning CAPN checkout..."; \
			git reset --hard; \
			git clean -fd; \
		fi; \
		if [ -n "$(CLUSTER_API_PROVIDER_NESTED_TAG)" ]; then \
			echo "Checking out tag $(CLUSTER_API_PROVIDER_NESTED_TAG)..."; \
			git fetch --tags --prune origin || echo "Warning: git fetch --tags failed (likely auth). Continuing with existing local refs."; \
			git checkout $(CLUSTER_API_PROVIDER_NESTED_TAG); \
		else \
			echo "Checking out branch $(CLUSTER_API_PROVIDER_NESTED_BRANCH)..."; \
			git checkout $(CLUSTER_API_PROVIDER_NESTED_BRANCH) 2>/dev/null || git checkout -b $(CLUSTER_API_PROVIDER_NESTED_BRANCH) origin/$(CLUSTER_API_PROVIDER_NESTED_BRANCH); \
			echo "Fast-forwarding branch..."; \
			git pull --ff-only origin $(CLUSTER_API_PROVIDER_NESTED_BRANCH) || true; \
		fi; \
	fi

build-containers: capn-clone
	@echo "Setting up Docker buildx for multi-arch builds..."
	@docker buildx create --use --name myri-builder 2>/dev/null || docker buildx use myri-builder || docker buildx use default
	@echo "Building virtualcluster manager..."
	@cd $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster && docker buildx build --platform linux/amd64,linux/arm64 -f Dockerfile-vc-manager -t vc-manager:latest .
	@echo "Building virtualcluster syncer..."
	@cd $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster && docker buildx build --platform linux/amd64,linux/arm64 -f Dockerfile-vc-syncer -t vc-syncer:latest .
	@echo "Building virtual network agent..."
	@if [ -f "$(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster/Dockerfile-vn-agent" ]; then \
		cd $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster && docker buildx build --platform linux/amd64,linux/arm64 -f Dockerfile-vn-agent -t vn-agent:latest .; \
	else \
		echo "Dockerfile-vn-agent not found; building vn-agent via CAPN build-images (amd64) and tagging vn-agent:latest..."; \
		$(MAKE) -C $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster VC_DOCKER_REGISTRY=virtualcluster build-images WHAT=cmd/vn-agent; \
		docker tag virtualcluster/vn-agent-amd64:latest vn-agent:latest; \
	fi
	@if [ -f Dockerfile.myriagent ]; then \
		echo "Building myriagent (BUILD_MYRIAGENT=1)..."; \
		docker buildx build --platform linux/amd64,linux/arm64 -f Dockerfile.myriagent -t myriagent:latest .; \
	else \
		echo "Skipping myriagent (set BUILD_MYRIAGENT=1 to enable)"; \
	fi

build-containers-local: capn-clone
	@echo "Building containers for local platform and loading into Docker..."
	@echo "Building virtualcluster manager..."
	@cd $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster && docker build -f Dockerfile.vc-manager -t vc-manager:latest .
	@echo "Building virtualcluster syncer..."
	@cd $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster && docker build -f Dockerfile.vc-syncer -t vc-syncer:latest .
	@echo "Building virtual network agent..."
	@if [ -f "$(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster/Dockerfile.vn-agent" ]; then \
		cd $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster && docker build -f Dockerfile.vn-agent -t vn-agent:latest .; \
	else \
		echo "Dockerfile-vn-agent not found; building vn-agent via CAPN build-images and tagging vn-agent:latest..."; \
		$(MAKE) -C $(CLUSTER_API_PROVIDER_NESTED_PATH)/virtualcluster VC_DOCKER_REGISTRY=virtualcluster build-images WHAT=cmd/vn-agent; \
		docker tag virtualcluster/vn-agent-amd64:latest vn-agent:latest; \
	fi
	@if [ -f Dockerfile.myriagent ]; then \
		echo "Building myriagent ..."; \
		docker build -f Dockerfile.myriagent -t myriagent:latest .; \
	else \
		echo "Skipping myriagent Dockerfile (Dockerfile.myriagent) not found "; \
	fi
	@echo "Saving and ingesting containers to registry..."
	@$(MAKE) save-and-ingest-containers

save-and-ingest-containers:
	@if [ ! -f ./$(NAME) ]; then \
		echo "Error: $(NAME) binary not found. Run 'make local' first."; \
		exit 1; \
	fi
	@echo "Creating registry data folder if needed..."
	@mkdir -p $(BUILD_OUTPUT_REGISTRY_DATA)
	@echo "Saving vc-manager:latest to tarball..."
	@docker save -o vc-manager-latest.tar vc-manager:latest
	@echo "Ingesting vc-manager:latest into registry..."
	@./$(NAME) ingest-registry --data-folder $(BUILD_OUTPUT_REGISTRY_DATA) --tar vc-manager-latest.tar --repo vc-manager --tag latest
	@echo "Saving vc-syncer:latest to tarball..."
	@docker save -o vc-syncer-latest.tar vc-syncer:latest
	@echo "Ingesting vc-syncer:latest into registry..."
	@./$(NAME) ingest-registry --data-folder $(BUILD_OUTPUT_REGISTRY_DATA) --tar vc-syncer-latest.tar --repo vc-syncer --tag latest
	@echo "Saving vn-agent:latest to tarball..."
	@docker save -o vn-agent-latest.tar vn-agent:latest
	@echo "Ingesting vn-agent:latest into registry..."
	@./$(NAME) ingest-registry --data-folder $(BUILD_OUTPUT_REGISTRY_DATA) --tar vn-agent-latest.tar --repo vn-agent --tag latest
	@if ! docker images myriagent:latest -q | grep -q .; then \
		echo "Error: myriagent:latest image not found. Ensure  Dockerfile.myriagent exists."; \
		exit 1; \
	fi
	@echo "Saving myriagent:latest to tarball..."
	@docker save -o myriagent-latest.tar myriagent:latest
	@echo "Ingesting myriagent:latest into registry..."
	@./$(NAME) ingest-registry --data-folder $(BUILD_OUTPUT_REGISTRY_DATA) --tar myriagent-latest.tar --repo myriagent --tag latest
	@echo "Cleaning up tarballs..."
	@rm -f vc-manager-latest.tar vc-syncer-latest.tar vn-agent-latest.tar myriagent-latest.tar
	@echo "All containers saved and ingested successfully!"

# Packaging targets
package-local: local build-containers-local
	@echo "Creating package for local platform..."
	@if [ ! -d "$(BUILD_OUTPUT_REGISTRY_DATA)" ]; then \
		echo "Error: Registry data not found at $(BUILD_OUTPUT_REGISTRY_DATA). Run 'make build-containers-local' first."; \
		exit 1; \
	fi
	@rm -rf .pkg-tmp-local
	@mkdir -p .pkg-tmp-local
	@cp $(NAME) .pkg-tmp-local/
	@cp $(CTL_NAME) .pkg-tmp-local/
	@cp -r $(BUILD_OUTPUT_REGISTRY_DATA) .pkg-tmp-local/
	@if [ -d hooks ]; then \
		cp -r hooks .pkg-tmp-local/; \
	fi
	@tar -czf $(NAME)-$(ORIG_GOOS)-$(ORIG_GOARCH)-$(PKG_VERSION).tar.gz -C .pkg-tmp-local .
	@rm -rf .pkg-tmp-local
	@echo "Package created: $(NAME)-$(ORIG_GOOS)-$(ORIG_GOARCH)-$(PKG_VERSION).tar.gz"

package-platforms: $(PLATFORMS)
	@echo "Creating packages for all platforms..."
	@if [ ! -d "$(BUILD_OUTPUT_REGISTRY_DATA)" ]; then \
		echo "Error: Registry data not found at $(BUILD_OUTPUT_REGISTRY_DATA). Run 'make build-containers-local' first."; \
		exit 1; \
	fi
	@for platform in $(PLATFORMS); do \
		OS=$$(echo $$platform | cut -d'/' -f1); \
		ARCH=$$(echo $$platform | cut -d'/' -f2); \
		echo "Packaging $$OS-$$ARCH..."; \
		rm -rf .pkg-tmp-$$OS-$$ARCH; \
		mkdir -p .pkg-tmp-$$OS-$$ARCH; \
		cp $(NAME)-$$OS-$$ARCH .pkg-tmp-$$OS-$$ARCH/$(NAME); \
		cp $(CTL_NAME)-$$OS-$$ARCH .pkg-tmp-$$OS-$$ARCH/$(CTL_NAME); \
		cp -r $(BUILD_OUTPUT_REGISTRY_DATA) .pkg-tmp-$$OS-$$ARCH/; \
		if [ -d hooks ]; then \
			cp -r hooks .pkg-tmp-$$OS-$$ARCH/; \
		fi; \
		tar -czf $(NAME)-$$OS-$$ARCH-$(PKG_VERSION).tar.gz -C .pkg-tmp-$$OS-$$ARCH .; \
		rm -rf .pkg-tmp-$$OS-$$ARCH; \
		echo "Created: $(NAME)-$$OS-$$ARCH-$(PKG_VERSION).tar.gz"; \
	done
	@echo "All platform packages created!"

package-all: all build-containers-local package-platforms
	@echo "All packages built successfully!"
