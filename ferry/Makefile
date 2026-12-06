build:
	go build -o /usr/local/bin/ferry ./cmd
local_build:
	go build -o ferry ./cmd/

FERRY_KEYRING_SERVICE ?= ferry
local_run:
	@FERRY_KEYRING_SERVICE=${FERRY_KEYRING_SERVICE} ./ferry

