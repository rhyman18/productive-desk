LABEL  := dev.desk.deskd
BIN    := $(HOME)/.local/bin/deskd
APP    := $(HOME)/.local/share/desk
DB     := $(HOME)/.config/desk/desk.sqlite
PLIST  := $(HOME)/Library/LaunchAgents/$(LABEL).plist
DOMAIN := gui/$(shell id -u)

BT_LABEL := dev.desk.bluetooth
BT_APP   := $(APP)/DeskBluetooth.app
BT_PLIST := $(HOME)/Library/LaunchAgents/$(BT_LABEL).plist

# NOTE: the settings the launchd plist gives deskd, so migrate, import, doctor and auth work on the
# installed database instead of the repo's .env.
PROD := APP_ENV=production APP_DEBUG=false APP_BASE_PATH=$(APP) SERVER_PORT=7777 \
	QUEUE_CONNECTION=sync CACHE_STORE=memory DATABASE_URL=sqlite://$(DB)

DEV_HOME := $(CURDIR)/storage/desk-dev
DEV      := DESK_HOME=$(DEV_HOME) SERVER_PORT=7778 APP_URL=http://127.0.0.1:7778 \
	DATABASE_URL=sqlite://$(DEV_HOME)/desk.sqlite

.PHONY: build test dev migrate import install install-bt uninstall restart logs doctor auth

build:
	go build -trimpath -o bin/deskd .

bin/DeskBluetooth.app: tools/btbattery/main.swift deploy/DeskBluetooth-Info.plist
	rm -rf $@
	mkdir -p $@/Contents/MacOS
	cp deploy/DeskBluetooth-Info.plist $@/Contents/Info.plist
	swiftc -O -o $@/Contents/MacOS/desk-bt tools/btbattery/main.swift
	codesign --force --sign - $@
	touch $@

test:
	go vet ./...
	go test ./...

dev:
	mkdir -p $(DEV_HOME)
	$(DEV) go run . migrate --force
	$(DEV) go run .

migrate: build
	mkdir -p $(dir $(DB))
	$(PROD) ./bin/deskd migrate --force
	chmod 600 $(DB)

# One-time move from the file-based deskd: stops it, then copies its state files into the database.
import: migrate
	-launchctl bootout $(DOMAIN)/$(LABEL) 2>/dev/null
	$(PROD) ./bin/deskd import $(ARGS)
	@echo "next: make install"

install: test migrate install-bt
	mkdir -p $(dir $(BIN)) $(APP) $(HOME)/Library/LaunchAgents $(HOME)/Library/Logs
	install -m 0755 bin/deskd $(BIN)
	rm -rf $(APP)/public
	cp -R public $(APP)/public
	mkdir -p $(APP)/storage
	sed -e "s|@BIN@|$(BIN)|g" -e "s|@APP@|$(APP)|g" -e "s|@DB@|$(DB)|g" -e "s|@HOME@|$(HOME)|g" deploy/$(LABEL).plist.tmpl > $(PLIST)
	-launchctl bootout $(DOMAIN)/$(LABEL) 2>/dev/null
	@sleep 1
	launchctl bootstrap $(DOMAIN) $(PLIST)
	@echo "deskd running at http://127.0.0.1:7777/ (logs: make logs)"

install-bt: bin/DeskBluetooth.app
	mkdir -p $(dir $(BT_APP)) $(HOME)/.config/desk $(HOME)/Library/LaunchAgents $(HOME)/Library/Logs
	rm -rf $(BT_APP)
	ditto bin/DeskBluetooth.app $(BT_APP)
	sed -e "s|@APP@|$(BT_APP)|g" -e "s|@HOME@|$(HOME)|g" deploy/$(BT_LABEL).plist.tmpl > $(BT_PLIST)
	-launchctl bootout $(DOMAIN)/$(BT_LABEL) 2>/dev/null
	@sleep 1
	launchctl bootstrap $(DOMAIN) $(BT_PLIST)
	@echo "battery helper installed (allow 'Desk Bluetooth' if macOS asks for Bluetooth access)"

uninstall:
	-launchctl bootout $(DOMAIN)/$(LABEL)
	-launchctl bootout $(DOMAIN)/$(BT_LABEL)
	rm -f $(PLIST) $(BIN) $(BT_PLIST)
	rm -rf $(BT_APP) $(APP)/public $(APP)/storage

restart:
	launchctl kickstart -k $(DOMAIN)/$(LABEL)

logs:
	tail -f $(HOME)/Library/Logs/deskd.log

doctor: build
	$(PROD) ./bin/deskd doctor

auth: build
	$(PROD) ./bin/deskd auth
