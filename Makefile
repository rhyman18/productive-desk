LABEL  := dev.desk.deskd
BIN    := $(HOME)/.local/bin/deskd
PLIST  := $(HOME)/Library/LaunchAgents/$(LABEL).plist
DOMAIN := gui/$(shell id -u)

BT_LABEL := dev.desk.bluetooth
BT_APP   := $(HOME)/.local/share/desk/DeskBluetooth.app
BT_PLIST := $(HOME)/Library/LaunchAgents/$(BT_LABEL).plist

.PHONY: build test install install-bt uninstall restart logs doctor auth

build:
	go build -trimpath -o bin/deskd ./cmd/deskd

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

install: test build install-bt
	mkdir -p $(dir $(BIN)) $(HOME)/Library/LaunchAgents $(HOME)/Library/Logs
	install -m 0755 bin/deskd $(BIN)
	sed -e "s|@BIN@|$(BIN)|g" -e "s|@HOME@|$(HOME)|g" deploy/$(LABEL).plist.tmpl > $(PLIST)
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
	rm -rf $(BT_APP)

restart:
	launchctl kickstart -k $(DOMAIN)/$(LABEL)

logs:
	tail -f $(HOME)/Library/Logs/deskd.log

doctor: build
	./bin/deskd doctor

auth: build
	./bin/deskd auth
