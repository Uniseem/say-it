.PHONY: server web models icons mac check-mac test speechcheck
APP = build/Say It.app/Contents

server: web
	go build -trimpath -o build/say-it-server ./cmd/server

web:
	cd web && npm ci && npm run build

models:
	python3 scripts/models/build.py

icons:
	swift scripts/icons.swift
	iconutil -c icns build/SayIt.iconset -o build/SayIt.icns

mac: models icons
	python3 scripts/editor.py
	mkdir -p "$(APP)/MacOS" "$(APP)/Frameworks" "$(APP)/Resources/models"
	python3 scripts/codex/bundle.py "$(APP)/Helpers" "$(APP)/Resources"
	cp assets/SayIt-small.svg build/editor.json build/SayIt.icns "$(APP)/Resources/"
	cp scripts/Info.plist "$(APP)/"
	cp .runtime/models/*.tzf .runtime/models/*.onnx .runtime/models/*.txt "$(APP)/Resources/models/"
	cp .runtime/models/libtinyasr.dylib "$(APP)/Frameworks/"
	install_name_tool -id @rpath/libtinyasr.dylib "$(APP)/Frameworks/libtinyasr.dylib"
	codesign --force --sign - "$(APP)/Frameworks/libtinyasr.dylib"
	swiftc -O -parse-as-library -target "$$(uname -m)-apple-macosx13.0" -import-objc-header native/macos/TinyASR.h native/macos/*.swift -L "$(APP)/Frameworks" -ltinyasr -Xlinker -rpath -Xlinker @executable_path/../Frameworks -o "$(APP)/MacOS/sayit"
	codesign --force --sign - "build/Say It.app"
	codesign --verify --strict "build/Say It.app"

check-mac: mac
	swiftc -parse-as-library -target "$$(uname -m)-apple-macosx13.0" -import-objc-header native/macos/TinyASR.h $(filter-out native/macos/Replay.swift,$(wildcard native/macos/*.swift)) scripts/qa/insertion.swift -L "$(APP)/Frameworks" -ltinyasr -Xlinker -rpath -Xlinker "@executable_path/Say It.app/Contents/Frameworks" -o build/check-insertion
	python3 scripts/qa/review.py build/check-insertion
	go test -c -o build/native-replay.test ./cmd/speechcheck
	SAYIT_TEST_DESKTOP="$(CURDIR)/$(APP)/MacOS/sayit" build/native-replay.test -test.run TestNativeReplay -test.v

speechcheck: server mac
	swiftc -O scripts/qa/voice.swift -o build/say-it-voice
	go build -trimpath -o build/speechcheck ./cmd/speechcheck

test: web
	go vet ./...
	mkdir -p build/unit
	go test -c -o build/unit/ ./internal/... ./cmd/speechcheck
	@set -e; unset SAYIT_LIVE_KEY SAYIT_DEEPSEEK_KEY; for exe in build/unit/*.test; do "$$exe"; done
