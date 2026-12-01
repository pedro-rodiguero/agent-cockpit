; Windows installer for cockpit: per user (no administrator), with a Start menu shortcut, an optional
; desktop one, cockpit on the user's PATH and an uninstaller listed in Settings › Apps.
; Built by the release workflow: iscc /DAppVersion=<tag> /DArch=<amd64|arm64> /DSourceDir=<dir> cockpit.iss

#ifndef AppVersion
  #define AppVersion "dev"
#endif
#ifndef Arch
  #define Arch "amd64"
#endif
#ifndef SourceDir
  #define SourceDir "."
#endif
#ifndef OutputDir
  #define OutputDir "."
#endif

[Setup]
AppId={{6F3D2B1E-8C4A-4E7B-9A51-2C0D7E4B9F18}
AppName=Agent Cockpit
AppVersion={#AppVersion}
AppPublisher=Pedro Rodiguero
AppPublisherURL=https://github.com/pedro-rodiguero/agent-cockpit
DefaultDirName={localappdata}\Programs\Agent Cockpit
DefaultGroupName=Agent Cockpit
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ChangesEnvironment=yes
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif
SetupIconFile=cockpit.ico
UninstallDisplayIcon={app}\cockpit.ico
UninstallDisplayName=Agent Cockpit
OutputDir={#OutputDir}
OutputBaseFilename=cockpit-{#AppVersion}-windows-{#Arch}-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes

[Tasks]
Name: desktopicon; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"

[Files]
Source: "{#SourceDir}\cockpit.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\cockpit-todo-server.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "cockpit.ico"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Agent Cockpit"; Filename: "{app}\cockpit.exe"; WorkingDir: "{%USERPROFILE}"; IconFilename: "{app}\cockpit.ico"
Name: "{autodesktop}\Agent Cockpit"; Filename: "{app}\cockpit.exe"; WorkingDir: "{%USERPROFILE}"; IconFilename: "{app}\cockpit.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\cockpit.exe"; Description: "{cm:LaunchProgram,Agent Cockpit}"; WorkingDir: "{%USERPROFILE}"; Flags: nowait postinstall skipifsilent

[Code]
// cockpit goes on the user's PATH so `cockpit` works in any new terminal; the uninstaller takes it off.
const EnvKey = 'Environment';

function PathHas(Paths, Dir: string): Boolean;
begin
  Result := Pos(';' + Uppercase(Dir) + ';', ';' + Uppercase(Paths) + ';') > 0;
end;

procedure AddToPath(Dir: string);
var
  Paths: string;
begin
  if not RegQueryStringValue(HKCU, EnvKey, 'Path', Paths) then Paths := '';
  if PathHas(Paths, Dir) then exit;
  if (Paths <> '') and (Copy(Paths, Length(Paths), 1) <> ';') then Paths := Paths + ';';
  RegWriteExpandStringValue(HKCU, EnvKey, 'Path', Paths + Dir);
end;

procedure RemoveFromPath(Dir: string);
var
  Paths: string;
  P: Integer;
begin
  if not RegQueryStringValue(HKCU, EnvKey, 'Path', Paths) then exit;
  Paths := ';' + Paths + ';';
  P := Pos(';' + Uppercase(Dir) + ';', Uppercase(Paths));
  if P = 0 then exit;
  Delete(Paths, P, Length(Dir) + 1);
  Paths := Copy(Paths, 2, Length(Paths) - 2);
  RegWriteExpandStringValue(HKCU, EnvKey, 'Path', Paths);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then AddToPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then RemoveFromPath(ExpandConstant('{app}'));
end;
