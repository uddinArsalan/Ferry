build:
	go build -o /usr/local/bin/ferry ./cmd
local_build:
	go build -o ferry ./cmd/

DB_URL=sqlite3://$(HOME)/.ferry/metadata.db

create_migration:
	migrate create -ext sql -dir ./migrations $(NAME)

migrate_up:
	migrate -path ./migrations -database "$(DB_URL)" up

migrate_down:
	migrate -path ./migrations -database "$(DB_URL)" down 1

migrate_force:
	migrate -path ./migrations -database "$(DB_URL)" force $(VERSION)

migrate_version:
	migrate -path ./migrations -database "$(DB_URL)" version

FERRY_KEYRING_SERVICE ?= ferry
local_run:
	@FERRY_KEYRING_SERVICE=${FERRY_KEYRING_SERVICE} ./ferry

