PACKAGE=github.com/argoproj/argo-rollouts
CURRENT_DIR=$(shell pwd)
DIST_DIR=${CURRENT_DIR}/dist
PATH := $(DIST_DIR):$(PATH)
PLUGIN_CLI_NAME?=kubectl-argo-rollouts
TEST_TARGET ?= ./...

BUILD_DATE=$(shell date -u +'%Y-%m-%dT%H:%M:%SZ')
GIT_COMMIT=$(shell git rev-parse HEAD)
GIT_TAG=$(shell if [ -z "`git status --porcelain`" ]; then git describe --exact-match --tags HEAD 2>/dev/null; fi)
GIT_TREE_STATE=$(shell if [ -z "`git status --porcelain`" ]; then echo "clean" ; else echo "dirty"; fi)
GIT_REMOTE_REPO=upstream
VERSION=$(shell if [ ! -z "${GIT_TAG}" ] ; then echo "${GIT_TAG}" | sed -e "s/^v//"  ; else cat VERSION ; fi)


TARGET_ARCH?=linux/amd64

# docker image publishing options
DOCKER_PUSH ?= false
IMAGE_TAG ?= latest
# build development images
DEV_IMAGE ?= false

# E2E variables
E2E_K8S_CONTEXT ?= rancher-desktop
E2E_INSTANCE_ID ?= argo-rollouts-e2e
E2E_TEST_OPTIONS ?=
# How many e2e tests run at the same time. Each test has its own namespace.
E2E_PARALLEL ?= 8
E2E_WAIT_TIMEOUT ?= 90
# How many times gotestsum reruns a failed e2e test. 0 turns reruns off, which
# is what you want when measuring how flaky the tests are.
E2E_RERUN_FAILS ?= 2
# Extra flags for the controller started by start-e2e
E2E_CONTROLLER_FLAGS ?=
# The e2e test binary runs the controller itself. E2E_CONTROLLER=external (read
# by the tests) makes it use a controller started by start-e2e instead, and
# E2E_CONTROLLER=off none at all.
#
# E2E_COVERAGE=true makes the e2e test binary record the coverage of the
# controller's packages in coverage-output-e2e, and of the packages of the
# kubectl plugin that the tests call. It is for the controller in the test
# binary: one started by start-e2e records its own. The tests that run the
# plugin's binary build it with coverage too then, and it records into the
# same directory.
E2E_COVERAGE ?= false
E2E_BUILD_FLAGS = --tags e2e
E2E_COVERAGE_RUN_FLAGS =
ifeq ($(E2E_COVERAGE),true)
E2E_COVERPKG = $(shell { go list -deps ./controller; go list -deps -test -tags e2e ./test/e2e | grep -E '/pkg/kubectl-argo-rollouts/|/argo-rollouts/server$$'; } | grep '^github.com/argoproj/argo-rollouts/' | grep -v ' \[' | sort -u | paste -sd, -)
# An empty -coverpkg would be accepted, and would record next to nothing.
E2E_BUILD_FLAGS += -cover -coverpkg=$(or $(E2E_COVERPKG),$(error could not list the packages of the controller for -coverpkg))
# go test passes a flag it does not know on to the test binary, and takes
# nothing after such a flag as a package: this one goes after the package.
E2E_COVERAGE_RUN_FLAGS = -test.gocoverdir='$(CURDIR)/coverage-output-e2e'
endif
# Where a controller inside the test binary notes that it recovered from a
# panic or did not stop cleanly. The test process that sees it fails, but a
# rerun of the failed tests is a process of its own and passes, and gotestsum
# goes by the rerun. So test-e2e looks at this file itself, after the reruns.
E2E_CONTROLLER_FAILURES = $(CURDIR)/e2e-controller-failures.txt
ifeq ($(E2E_RERUN_FAILS),0)
E2E_RERUN_ARGS =
else
E2E_RERUN_ARGS = --rerun-fails-report=rerunreport.txt --rerun-fails=$(E2E_RERUN_FAILS)
endif
GOPATH ?= $(shell go env GOPATH)

# Global toolchain configuration
NODE_OPTIONS=""

override LDFLAGS += \
  -X ${PACKAGE}/utils/version.version=${VERSION} \
  -X ${PACKAGE}/utils/version.buildDate=${BUILD_DATE} \
  -X ${PACKAGE}/utils/version.gitCommit=${GIT_COMMIT} \
  -X ${PACKAGE}/utils/version.gitTreeState=${GIT_TREE_STATE}

ifneq (${GIT_TAG},)
IMAGE_TAG=${GIT_TAG}
override LDFLAGS += -X ${PACKAGE}.gitTag=${GIT_TAG}
endif

ifeq (${DOCKER_PUSH},true)
ifndef IMAGE_NAMESPACE
$(error IMAGE_NAMESPACE must be set to push images (e.g. IMAGE_NAMESPACE=quay.io/argoproj))
endif
endif

ifdef IMAGE_NAMESPACE
IMAGE_PREFIX=${IMAGE_NAMESPACE}/
endif

## protoc,my.proto
define protoc
	# protoc $(1)
    PATH=${DIST_DIR}:$$PATH protoc \
      -I /usr/local/include \
      -I ${DIST_DIR}/protoc-include \
      -I . \
      -I ./vendor \
      -I ${GOPATH}/src \
      -I ${GOPATH}/pkg/mod/github.com/gogo/protobuf@v1.3.2/gogoproto \
      -I ${GOPATH}/pkg/mod/github.com/grpc-ecosystem/grpc-gateway@v1.16.0/third_party/googleapis \
      --gogofast_out=plugins=grpc:${CURDIR} \
      --grpc-gateway_out=logtostderr=true:${CURDIR} \
      --swagger_out=logtostderr=true,fqn_for_swagger_name=true:. \
      $(1)
endef

.PHONY: all
all: controller image

##@ Development
.PHONY: go-mod-vendor
go-mod-vendor: ## downloads vendor files needed by tools.go (i.e. go_install)
	go mod tidy
	go mod vendor

.PHONY: lint
lint: go-mod-vendor ## run all linters
	golangci-lint run --fix

.PHONY: install-go-tools-local
install-go-tools-local: go-mod-vendor ## install all go tools
	./hack/installers/install-codegen-go-tools.sh

.PHONY: install-protoc-local
install-protoc-local: ## install protoc tool
	./hack/installers/install-protoc.sh

.PHONY: install-devtools-local
install-devtools-local: ## install dev tools
	./hack/installers/install-dev-tools.sh

# Installs all tools required to build and test locally
.PHONY: install-tools-local
install-tools-local: install-go-tools-local install-protoc-local install-devtools-local

TYPES := $(shell find pkg/apis/rollouts/v1alpha1 -type f -name '*.go' -not -name openapi_generated.go -not -name '*generated*' -not -name '*test.go')
APIMACHINERY_PKGS=k8s.io/apimachinery/pkg/util/intstr,+k8s.io/apimachinery/pkg/api/resource,+k8s.io/apimachinery/pkg/runtime/schema,+k8s.io/apimachinery/pkg/runtime,k8s.io/apimachinery/pkg/apis/meta/v1,k8s.io/api/core/v1,k8s.io/api/batch/v1
PKG := $(shell go list ./pkg/apis/rollouts/v1alpha1)

.PHONY: install-toolchain
install-toolchain: install-go-tools-local install-protoc-local

##@ Code Generation

# generates all auto-generated code
.PHONY: codegen
codegen: go-mod-vendor gen-proto gen-k8scodegen gen-openapi gen-mocks gen-crd manifests docs

# generates all files related to proto files
.PHONY: gen-proto
gen-proto: k8s-proto api-proto ui-proto

# generates the .proto files affected by changes to types.go
.PHONY: k8s-proto
k8s-proto: go-mod-vendor install-protoc-local install-go-tools-local $(TYPES) ## generate kubernetes protobuf files
	mkdir -p ${PKG}
	# Remove old generated files (including any symlinks)
	rm -f pkg/apis/rollouts/v1alpha1/generated.proto
	rm -f pkg/apis/rollouts/v1alpha1/generated.pb.go
	cp -f $(CURDIR)/pkg/apis/rollouts/v1alpha1/*.* ${PKG}/
	# Create symlink to work around go-to-protobuf path resolution issue in k8s.io/code-generator v0.34+
	ln -sf $(CURDIR)/pkg/apis/rollouts/v1alpha1/generated.proto ${PKG}/generated.proto
	PATH=${DIST_DIR}:$$PATH GOPATH=${GOPATH} go-to-protobuf \
		--go-header-file=./hack/custom-boilerplate.go.txt \
		--packages=${PKG} \
		--apimachinery-packages=${APIMACHINERY_PKGS} \
		--proto-import=${CURDIR}/vendor \
		--proto-import=${GOPATH}/src \
		--proto-import=${DIST_DIR}/protoc-include
	# Remove the symlink before copying back
	rm -f ${PKG}/generated.proto
	cp -Rf $(CURDIR)/github.com/argoproj/argo-rollouts/pkg . | true
	# cleaning up
	rm -Rf $(CURDIR)/github.com/
	rm -Rf $(CURDIR)/k8s.io/

# generates *.pb.go, *.pb.gw.go, swagger from .proto files
.PHONY: api-proto
api-proto: go-mod-vendor k8s-proto ## generate api protobuf files
	mkdir -p ${PKG}
	cp -f $(CURDIR)/pkg/apis/rollouts/v1alpha1/generated.proto ${PKG}
	$(call protoc,pkg/apiclient/rollout/rollout.proto)
	cp -Rf $(CURDIR)/github.com/argoproj/argo-rollouts/pkg . | true
	# cleaning up
	rm -Rf $(CURDIR)/github.com/

# generates ui related proto files
.PHONY: ui-proto
ui-proto: ## generate ui protobuf files
	pnpm --dir ui run protogen

# generates k8s client, informer, lister, deepcopy from types.go
.PHONY: gen-k8scodegen
gen-k8scodegen: go-mod-vendor ## generate kubernetes codegen files
	./hack/update-codegen.sh

# generates ./manifests/crds/
.PHONY: gen-crd
gen-crd: go-mod-vendor install-go-tools-local ## generate crd manifests
	go run -mod=mod ./hack/gen-crd-spec/main.go

# generates mock files from interfaces
.PHONY: gen-mocks
gen-mocks: install-go-tools-local ## generate mock files
	./hack/update-mocks.sh

gen-mocks-fast:
	./hack/update-mocks.sh

# generates openapi_generated.go
.PHONY: gen-openapi
gen-openapi: install-go-tools-local $(DIST_DIR)/openapi-gen ## generate openapi files
	PATH=${DIST_DIR}:$$PATH GOPATH=${GOPATH} openapi-gen ${CURRENT_DIR}/pkg/apis/rollouts/v1alpha1 \
		--go-header-file ${CURRENT_DIR}/hack/custom-boilerplate.go.txt \
		--output-pkg github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1 \
		--output-dir ${CURRENT_DIR}/pkg/apis/rollouts/v1alpha1 \
		--output-file openapi_generated.go \
		--report-filename ${CURRENT_DIR}/pkg/apis/api-rules/violation_exceptions.list

##@ Plugins

.PHONY: plugin
plugin: ui/dist ## build plugin
	cp -r ui/dist/app/* server/static
	CGO_ENABLED=0 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/${PLUGIN_CLI_NAME} ./cmd/kubectl-argo-rollouts

ui/dist:
	pnpm --dir ui install
	pnpm --dir ui run build

.PHONY: plugin-linux
plugin-linux: ui/dist ## build plugin for linux
	cp -r ui/dist/app/* server/static
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/${PLUGIN_CLI_NAME}-linux-amd64 ./cmd/kubectl-argo-rollouts
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/${PLUGIN_CLI_NAME}-linux-arm64 ./cmd/kubectl-argo-rollouts

.PHONY: plugin-darwin
plugin-darwin: ui/dist ## build plugin for darwin
	cp -r ui/dist/app/* server/static
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/${PLUGIN_CLI_NAME}-darwin-amd64 ./cmd/kubectl-argo-rollouts
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/${PLUGIN_CLI_NAME}-darwin-arm64 ./cmd/kubectl-argo-rollouts

.PHONY: plugin-windows
plugin-windows: ui/dist  ## build plugin for windows
	cp -r ui/dist/app/* server/static
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/${PLUGIN_CLI_NAME}-windows-amd64 ./cmd/kubectl-argo-rollouts

##@ Build

.PHONY: controller
controller: ## build controller binary
	CGO_ENABLED=0 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/rollouts-controller ./cmd/rollouts-controller


.PHONY: builder-image
builder-image: ## build builder image
	DOCKER_BUILDKIT=1 docker build  -t $(IMAGE_PREFIX)argo-rollouts-ci-builder:$(IMAGE_TAG) --target builder .
		@if [ "$(DOCKER_PUSH)" = "true" ] ; then docker push $(IMAGE_PREFIX)argo-rollouts:$(IMAGE_TAG) ; fi

.PHONY: image
image:
ifeq ($(DEV_IMAGE), true)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/step-plugin-e2e-linux-amd64 ./test/cmd/step-plugin-e2e
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/resource-plugin-e2e-linux-amd64 ./test/cmd/resource-plugin-e2e
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -v -ldflags '${LDFLAGS}' -o ${DIST_DIR}/rollouts-controller-linux-amd64 ./cmd/rollouts-controller
	DOCKER_BUILDKIT=1 docker build --platform=$(TARGET_ARCH) -t $(IMAGE_PREFIX)argo-rollouts:$(IMAGE_TAG) -f Dockerfile.dev ${DIST_DIR}
else
	DOCKER_BUILDKIT=1 docker build --platform=$(TARGET_ARCH) -t $(IMAGE_PREFIX)argo-rollouts:$(IMAGE_TAG)  .
endif
	@if [ "$(DOCKER_PUSH)" = "true" ] ; then docker push $(IMAGE_PREFIX)argo-rollouts:$(IMAGE_TAG) ; fi


# Build sample plugin with debug info
# https://www.jetbrains.com/help/go/attach-to-running-go-processes-with-debugger.html
.PHONY: build-sample-metric-plugin-debug
build-sample-metric-plugin-debug: ## build sample metric plugin with debug info
	go build -gcflags="all=-N -l" -o plugin-bin/metric-plugin test/cmd/metrics-plugin-sample/main.go

.PHONY: build-sample-traffic-plugin-debug
build-sample-traffic-plugin-debug: ## build sample traffic plugin with debug info
	go build -gcflags="all=-N -l" -o plugin-bin/traffic-plugin test/cmd/trafficrouter-plugin-sample/main.go

.PHONY: build-sample-step-plugin-debug
build-sample-step-plugin-debug: ## build sample traffic plugin with debug info
	go build -gcflags="all=-N -l" -o plugin-bin/step-plugin test/cmd/step-plugin-sample/main.go

.PHONY: plugin-image
plugin-image: ## build plugin image
	DOCKER_BUILDKIT=1 docker build --platform=$(TARGET_ARCH) --target kubectl-argo-rollouts -t $(IMAGE_PREFIX)kubectl-argo-rollouts:$(IMAGE_TAG) .
	if [ "$(DOCKER_PUSH)" = "true" ] ; then docker push $(IMAGE_PREFIX)kubectl-argo-rollouts:$(IMAGE_TAG) ; fi

##@ Test

.PHONY: test
test: test-kustomize ## run all tests
	@make test-unit

.PHONY: test-kustomize
test-kustomize: ## run kustomize tests
	./test/kustomize/test.sh

setup-e2e:
	@kubectl apply --server-side --force-conflicts --context='${E2E_K8S_CONTEXT}' -f manifests/crds/rollout-crd.yaml
	@kubectl apply --server-side --force-conflicts --context='${E2E_K8S_CONTEXT}' -f manifests/crds/rollout-plugin-crd.yaml
	@kubectl apply --context='${E2E_K8S_CONTEXT}' -n argo-rollouts -f test/e2e/step-plugin/argo-rollouts-config.yaml
	@kubectl patch --context='${E2E_K8S_CONTEXT}' configmap argo-rollouts-config -n argo-rollouts --type merge --patch-file test/e2e/rolloutplugin/argo-rollouts-config.yaml
	@rm -rf plugin-bin
	@go build -gcflags="all=-N -l" -o plugin-bin/e2e-step-plugin test/cmd/step-plugin-e2e/main.go
	@go build -gcflags="all=-N -l" -o plugin-bin/e2e-resource-plugin test/cmd/resource-plugin-e2e/main.go

.PHONY: start-e2e
start-e2e: ## start e2e test environment
	mkdir -p coverage-output-e2e
	GOCOVERDIR=coverage-output-e2e go run -cover ./cmd/rollouts-controller/main.go --instance-id ${E2E_INSTANCE_ID} --loglevel debug --kloglevel 6 --controllers=rolloutplugin --analysis-shared-secret-namespace argo-rollouts ${E2E_CONTROLLER_FLAGS}

.PHONY: build-e2e
build-e2e: ## compile the e2e tests without running them
	go test ${E2E_BUILD_FLAGS} -c -o /dev/null ./test/e2e

.PHONY: test-e2e
test-e2e: install-devtools-local
	@mkdir -p coverage-output-e2e
	@rm -f '${E2E_CONTROLLER_FAILURES}'
	@status=0; \
	E2E_CONTROLLER_FAILURES='${E2E_CONTROLLER_FAILURES}' ${DIST_DIR}/gotestsum ${E2E_RERUN_ARGS} --junitfile=junit-e2e-test.xml --format=testname --packages="./test/e2e" -- -timeout 60m -count 1 ${E2E_BUILD_FLAGS} -p ${E2E_PARALLEL} -parallel ${E2E_PARALLEL} -shuffle=on -v --short ./test/e2e ${E2E_COVERAGE_RUN_FLAGS} ${E2E_TEST_OPTIONS} || status=$$?; \
	if [ -s '${E2E_CONTROLLER_FAILURES}' ]; then \
		echo "FAIL: the controller inside the test binary had a problem during this run:"; \
		cat '${E2E_CONTROLLER_FAILURES}'; \
		exit 1; \
	fi; \
	exit $$status

.PHONY: test-e2e-rolloutplugin
test-e2e-rolloutplugin: ## run the RolloutPlugin e2e tests only
	$(MAKE) test-e2e E2E_TEST_OPTIONS="-run '^TestRolloutPlugin' ${E2E_TEST_OPTIONS}"

.PHONY: test-unit
 test-unit: install-devtools-local ## run unit tests
	mkdir -p coverage-output-unit
	${DIST_DIR}/gotestsum --junitfile=junit-unit-test.xml --format=testname -- `go list ./... | grep -v ./test/cmd/metrics-plugin-sample` -cover -test.gocoverdir=$(CURDIR)/coverage-output-unit


.PHONY: coverage
coverage: test ## run coverage tests
	go tool cover -html=coverage.out -o coverage.html
	open coverage.html

.PHONY: manifests
manifests: ## generate manifests e.g. CRD, RBAC etc.
	REGISTRY_NAMESPACE=$(REGISTRY_NAMESPACE) IMAGE_TAG=$(IMAGE_TAG) ./hack/update-manifests.sh

.PHONY: clean
clean: ## clean up build artifacts
	-rm -rf ${CURRENT_DIR}/dist
	-rm -rf ${CURRENT_DIR}/ui/dist
	-rm -Rf ${CURRENT_DIR}/github.com/
	-rm -Rf ${CURRENT_DIR}/k8s.io/

.PHONY: precheckin
precheckin: test lint

##@ Docs

# convenience target to run `mkdocs serve` using a docker container
.PHONY: serve-docs
serve-docs: docs ## serve docs locally
	docker run --rm -it -p 8000:8000 -v ${CURRENT_DIR}:/docs squidfunk/mkdocs-material serve -a 0.0.0.0:8000

.PHONY: docs
docs: go-mod-vendor install-go-tools-local ## build docs
	go run -mod=mod ./hack/gen-docs/main.go

##@ Release

.PHONY: release-docs
release-docs: docs ## build and deploy docs
	docker run --rm -it \
		-v ~/.ssh:/root/.ssh \
		-v ${CURRENT_DIR}:/docs \
		-v ~/.gitconfig:/root/.gitconfig \
		squidfunk/mkdocs-material gh-deploy -r ${GIT_REMOTE_REPO}

.PHONY: release-precheck
release-precheck: manifests ## precheck release
	@if [ "$(GIT_TREE_STATE)" != "clean" ]; then echo 'git tree state is $(GIT_TREE_STATE)' ; exit 1; fi
	@if [ -z "$(GIT_TAG)" ]; then echo 'commit must be tagged to perform release' ; exit 1; fi
	@if [ "$(GIT_TAG)" != "v`cat VERSION`" ]; then echo 'VERSION does not match git tag'; exit 1; fi

.PHONY: release-plugins
release-plugins: ## build and push plugins
	./hack/build-release-plugins.sh

.PHONY: release
release: release-precheck precheckin image plugin-image release-plugins

.PHONY: trivy
trivy: ## run trivy scan
	@trivy fs --clear-cache
	@trivy fs .

.PHONY: checksums
checksums:
	shasum -a 256 ./dist/kubectl-argo-rollouts-* | awk -F './dist/' '{print $$1 $$2}' > ./dist/argo-rollouts-checksums.txt


help: ## Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
