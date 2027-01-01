$ErrorActionPreference = 'Stop'
Set-Location "$PSScriptRoot\.."
go run ./scripts/models
if ($LASTEXITCODE) { exit $LASTEXITCODE }
New-Item -ItemType Directory -Force -Path build\models | Out-Null
Copy-Item .runtime\models\* build\models
go build -trimpath -tags mygo_noinspector -ldflags "-H windowsgui" -o build\sayit.exe ./cmd/sayit
exit $LASTEXITCODE
