#define Version "0.1.5"
[Setup]
AppId=Uniseem.SayIt
AppName=Say It
AppVersion={#Version}
AppPublisher=Uniseem
AppPublisherURL=https://github.com/Uniseem/say-it
DefaultDirName={localappdata}\Programs\Say It
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
SetupIconFile=..\native\windows\SayIt.ico
Uninstallable=not IsPortableUpdate
CreateUninstallRegKey=not IsPortableUpdate
UninstallDisplayIcon={app}\sayit.exe
OutputDir=..
OutputBaseFilename=Say-It-Windows-x64-Setup
Compression=lzma2/fast
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
[Files]
Source: "..\build\windows\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs
[Icons]
Name: "{userprograms}\Say It"; Filename: "{app}\sayit.exe"; WorkingDir: "{app}"; IconFilename: "{app}\SayIt.ico"; AppUserModelID: "Uniseem.SayIt"; Check: not IsPortableUpdate
[Run]
Filename: "{app}\sayit.exe"; Description: "Launch Say It"; Flags: nowait postinstall skipifsilent
Filename: "{app}\sayit.exe"; Flags: nowait; Check: IsUpdate

[Code]
function IsPortableUpdate: Boolean;
begin
  Result := ExpandConstant('{param:SAYITPORTABLE|0}') = '1';
end;

function IsUpdate: Boolean;
begin
  Result := ExpandConstant('{param:SAYITUPDATE|0}') = '1';
end;
