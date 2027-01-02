$ErrorActionPreference = 'Stop'
Set-Location "$PSScriptRoot\.."
python scripts/models/build.py
if ($LASTEXITCODE) { exit $LASTEXITCODE }
$dest = Join-Path $PWD 'build/windows'
dotnet publish native/windows/SayIt.csproj -c Release -r win-x64 -p:Platform=x64 --self-contained true -o $dest
if ($LASTEXITCODE) { exit $LASTEXITCODE }
New-Item -ItemType Directory -Force -Path "$dest/models" | Out-Null
Copy-Item .runtime/models/tinyasr.dll $dest
python scripts/codex/bundle.py "$dest"
if ($LASTEXITCODE) { exit $LASTEXITCODE }
python scripts/editor.py
if ($LASTEXITCODE) { exit $LASTEXITCODE }
Copy-Item build/editor.json $dest
Copy-Item .runtime/models/*.tzf,.runtime/models/*.onnx,.runtime/models/TinyASR-LICENSE.txt "$dest/models"

$vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
$vs = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
if (!$vs) { throw 'MSVC x64 is required' }
$vcvars = Join-Path $vs 'VC\Auxiliary\Build\vcvars64.bat'
$cmd = 'call "{0}" && cl /nologo /EHsc /std:c++17 /utf-8 /MT scripts\qa\qq.cpp /Fobuild\qq.obj /Febuild\check-qq.exe && build\check-qq.exe && cl /nologo /EHsc /std:c++17 /DUNICODE /D_UNICODE /utf-8 /O2 /MT /LD native\windows\System.cpp /Fobuild\System.obj /Febuild\windows\SayItSystem.dll /link /IMPLIB:build\SayItSystem.lib' -f $vcvars
& cmd.exe /d /c $cmd
exit $LASTEXITCODE
