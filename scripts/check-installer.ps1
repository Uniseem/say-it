$ErrorActionPreference = 'Stop'
Set-Location "$PSScriptRoot\.."

function Invoke-CheckedInstaller([string]$Program, [string[]]$Options) {
    $job = Start-Process -FilePath $Program -ArgumentList $Options -Wait -PassThru
    if ($job.ExitCode -ne 0) { throw "Installer returned $($job.ExitCode)" }
}

$tools = Join-Path $PWD '.runtime\inno'
New-Item -ItemType Directory -Force $tools | Out-Null
$compiler = Join-Path $tools 'compiler.exe'
Invoke-WebRequest -Uri 'https://github.com/jrsoftware/issrc/releases/download/is-6_7_3/innosetup-6.7.3.exe' -OutFile $compiler
if ((Get-FileHash $compiler).Hash -ne '9c73c3bae7ed48d44112a0f48e66742c00090bdb5bef71d9d3c056c66e97b732') {
    throw 'Inno Setup checksum mismatch'
}
$quiet = @('/SP-', '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART')
Invoke-CheckedInstaller $compiler ($quiet + @('/PORTABLE=1', '/CURRENTUSER', '/NOICONS', "/DIR=""$tools\portable"""))
& "$tools\portable\ISCC.exe" /Qp .\scripts\windows.iss
if ($LASTEXITCODE) { throw 'ISCC failed' }

$registry = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Uniseem.SayIt_is1'
if (Test-Path $registry) { throw 'Use a clean runner profile for this installation check' }
$dest = Join-Path $tools ('SayIt-Test-' + [guid]::NewGuid().ToString('N'))
$shell = New-Object -ComObject WScript.Shell
$programs = $shell.SpecialFolders.Item('Programs')
$link = Join-Path $programs 'Say It.lnk'
if (Test-Path $link) { throw 'Use a clean Start menu for this installation check' }
$log = Join-Path $tools 'install.log'
$setup = Join-Path $PWD 'Say-It-Windows-x64-Setup.exe'
try {
    Invoke-CheckedInstaller $setup ($quiet + @("/DIR=""$dest""", "/LOG=""$log"""))
    if (!(Test-Path $link)) {
        Select-String -Path $log -Pattern 'Creating shortcut|\.lnk|Failed to create' | ForEach-Object { Write-Host $_.Line }
        throw 'Missing Start menu shortcut'
    }
    $shortcut = $shell.CreateShortcut($link)
    if ($shortcut.TargetPath -ne "$dest\sayit.exe") { throw 'Wrong Start menu target' }
    if (!$shortcut.IconLocation.StartsWith("$dest\SayIt.ico", [System.StringComparison]::OrdinalIgnoreCase)) { throw 'Wrong Start menu icon' }
    if ((Get-FileHash "$dest\SayIt.ico").Hash -ne (Get-FileHash '.\native\windows\SayIt.ico').Hash) { throw 'Installed icon mismatch' }
    if ((Get-FileHash "$dest\codex.exe").Hash -ne (Get-FileHash '.\build\windows\codex.exe').Hash) { throw 'Installed agent mismatch' }
    if ((Get-FileHash "$dest\sayit.exe").Hash -ne (Get-FileHash '.\build\windows\sayit.exe').Hash) { throw 'Installed binary mismatch' }
    if ((Get-Content "$dest\commit.txt" -Raw).Trim() -ne $env:BUILD_SHA) { throw 'Installer revision mismatch' }
    if ((Get-ItemProperty $registry).DisplayVersion -ne '0.1.5') { throw 'Missing installed app registration' }
    Write-Host 'Verified Start menu entry, installed app registration and binary'
} finally {
    if (Test-Path "$dest\unins000.exe") { Invoke-CheckedInstaller "$dest\unins000.exe" $quiet }
}
if ((Test-Path $link) -or (Test-Path $registry)) { throw 'Uninstall left stale entries' }
Write-Host 'Verified uninstallation'
$portable = Join-Path $tools ('SayIt-Portable-' + [guid]::NewGuid().ToString('N'))
Invoke-CheckedInstaller $setup ($quiet + @('/SAYITPORTABLE=1', "/DIR=""$portable"""))
if ((Test-Path $link) -or (Test-Path $registry) -or (Test-Path "$portable\unins000.exe")) { throw 'Portable update registered an installation' }
if ((Get-FileHash "$portable\sayit.exe").Hash -ne (Get-FileHash '.\build\windows\sayit.exe').Hash) { throw 'Portable update mismatch' }
Write-Host 'Verified portable update without registration'
