### Makefile --- 

## Author: shell@dsk
## Version: $Id: Makefile,v 0.0 2020/04/29 14:02:48 shell Exp $
## Keywords: 
## X-URL: 
LEVEL=NOTICE
VERSION=$(shell head -n 1 debian/changelog | sed -E 's/.*\((.*)\).*/\1/g')
GIT_COMMIT=$(shell git rev-list -1 HEAD | head -c 8)
GOLANGCI_LINT ?= golangci-lint
GO_PACKAGES := ./doh/... ./drivers/... ./iplist/... ./rrtree/...
empty :=
space := $(empty) $(empty)
comma := ,

all: clean build

clean:
	rm -rf bin pkg debuild *.log

clean-deb:
	debian/rules clean

.PHONY: build bin/doh fmt check-format vet race unittest coverage complexity lint test
build: bin/doh

bin/doh:
	mkdir -p bin
	go build -o bin/doh -ldflags "-s -X main.Version=$(VERSION)-$(GIT_COMMIT)" github.com/shell909090/doh/doh

install: bin/doh
	install -d $(DESTDIR)/usr/bin/
	install -m 755 -s bin/doh $(DESTDIR)/usr/bin/

test:
	$(MAKE) check-format
	$(MAKE) vet
	$(MAKE) race
	$(MAKE) coverage
	$(MAKE) complexity
	$(MAKE) build

fmt:
	gofmt -w $$(git ls-files --cached --others --exclude-standard -- '*.go')

check-format:
	@set -eu; \
	unformatted=$$(git ls-files --cached --others --exclude-standard -z -- '*.go' | xargs -0 gofmt -l); \
	if [ -n "$$unformatted" ]; then printf 'FAIL: run gofmt on:\n%s\n' "$$unformatted"; exit 1; fi

vet:
	go vet ./...

race:
	go test -race -count=1 -timeout 90s ./...

unittest: coverage

coverage:
	@set -eu; \
	profile=$$(mktemp); \
	trap 'rm -f "$$profile"' EXIT HUP INT TERM; \
	go test -count=1 -timeout 60s -covermode=atomic \
		-coverpkg=$(subst $(space),$(comma),$(GO_PACKAGES)) \
		-coverprofile="$$profile" $(GO_PACKAGES); \
	awk -f scripts/check_coverage.awk "$$profile"

complexity:
	$(GOLANGCI_LINT) run --config .golangci.yml --tests=false \
		--enable-only=gocyclo,gocognit,maintidx $(GO_PACKAGES)
	@echo 'PASS: McCabe <= 10, cognitive complexity <= 15, function MI >= 30'

lint:
	$(MAKE) check-format
	$(MAKE) vet
	$(MAKE) complexity

benchmark:
	go test -v github.com/shell909090/doh/iplist -bench . -benchmem

build-deb:
	dpkg-buildpackage --no-sign
	mkdir -p debuild
	mv -f ../doh_* debuild

testquery:
	scripts/test.sh basic
	scripts/test.sh drivers
	scripts/test.sh edns
	scripts/test.sh rfc8484
	scripts/test.sh google
	scripts/test.sh http
	scripts/test.sh https

test-public:
	scripts/diagdns www.twitter.com www.baidu.com www.google.com www.taobao.com www.jd.com open.163.com github.com en.wikipedia.org www.startpage.com

### Makefile ends here
