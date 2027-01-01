.PHONY: server web models mac test speechcheck
APP = build/Say It.app/Contents

server: web
	go build -trimpath -o build/say-it-server ./cmd/server

web:
	cd web && npm ci && npm run build && npx astryx doctor --built dist

models:
	go run ./scripts/models

mac: models
	mkdir -p "$(APP)/MacOS" "$(APP)/Resources/models"
	cp scripts/Info.plist "$(APP)/"
	cp .runtime/models/*.tzf .runtime/models/*.onnx .runtime/models/*.txt .runtime/models/*.dylib "$(APP)/Resources/models/"
	go build -tags mygo_noinspector -trimpath -o "$(APP)/MacOS/sayit" ./cmd/sayit
	codesign --force --sign - "$(APP)/Resources/models/libtinyasr.dylib"
	codesign --force --sign - "build/Say It.app"
	codesign --verify --strict "build/Say It.app"

speechcheck: server mac
	swiftc -O scripts/qa/voice.swift -o build/say-it-voice
	go build -trimpath -o build/speechcheck ./cmd/speechcheck

test: web
	go vet ./...
	mkdir -p build/unit
	go test -c -o build/unit/ ./internal/... ./cmd/speechcheck
	@set -e; unset SAYIT_LIVE_KEY SAYIT_DEEPSEEK_KEY; for exe in build/unit/*.test; do "$$exe"; done
