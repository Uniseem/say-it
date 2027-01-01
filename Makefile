.PHONY: server web models mac test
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

test: web
	go vet ./...
	go test ./...
