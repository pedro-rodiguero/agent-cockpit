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

; The shortcuts start cockpit in a console host of its own (conhost.exe), so it opens in a window of
; its own with its icon, rather than in a tab of Windows Terminal, which Windows 11 would otherwise
; pick; -window gives that window its title, size and font.
[Icons]
Name: "{autoprograms}\Agent Cockpit"; Filename: "{sys}\conhost.exe"; Parameters: """{app}\cockpit.exe"" -window"; WorkingDir: "{%USERPROFILE}"; IconFilename: "{app}\cockpit.exe"
Name: "{autodesktop}\Agent Cockpit"; Filename: "{sys}\conhost.exe"; Parameters: """{app}\cockpit.exe"" -window"; WorkingDir: "{%USERPROFILE}"; IconFilename: "{app}\cockpit.exe"; Tasks: desktopicon

[Run]
Filename: "{sys}\conhost.exe"; Parameters: """{app}\cockpit.exe"" -window"; Description: "{cm:LaunchProgram,Agent Cockpit}"; WorkingDir: "{%USERPROFILE}"; Flags: nowait postinstall skipifsilent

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

// Before this installer, cockpit came as a zip: people ran cockpit.exe from where they unpacked it,
// usually Downloads, or put it on their PATH. Setup cannot replace those copies, so it offers to remove
// them; otherwise an old cockpit keeps opening, and an old pane server keeps running the panes.
var
  OldCopies: TStringList;

procedure AddIfCockpit(Dir: string);
var
  F: string;
begin
  if Dir = '' then exit;
  F := AddBackslash(RemoveQuotes(Dir)) + 'cockpit.exe';
  if (CompareText(F, ExpandConstant('{app}\cockpit.exe')) <> 0) and FileExists(F) and (OldCopies.IndexOf(F) < 0) then
    OldCopies.Add(F);
end;

procedure AddFromPath(Paths: string);
var
  P: Integer;
begin
  Paths := Paths + ';';
  P := Pos(';', Paths);
  while P > 0 do
  begin
    AddIfCockpit(Trim(Copy(Paths, 1, P - 1)));
    Delete(Paths, 1, P);
    P := Pos(';', Paths);
  end;
end;

// AddFromFolder looks for cockpit.exe in Dir and the folders under it, Depth levels down.
procedure AddFromFolder(Dir: string; Depth: Integer);
var
  R: TFindRec;
begin
  AddIfCockpit(Dir);
  if (Depth = 0) or not FindFirst(AddBackslash(Dir) + '*', R) then exit;
  try
    repeat
      if (R.Attributes and FILE_ATTRIBUTE_DIRECTORY <> 0) and (R.Name <> '.') and (R.Name <> '..') then
        AddFromFolder(AddBackslash(Dir) + R.Name, Depth - 1);
    until not FindNext(R);
  finally
    FindClose(R);
  end;
end;

// FindOldCopies looks on the PATH setup was started with, which holds the user's PATH already expanded,
// and in Downloads.
function FindOldCopies: TStringList;
begin
  OldCopies := TStringList.Create;
  AddFromPath(GetEnv('PATH'));
  AddFromFolder(ExpandConstant('{%USERPROFILE}\Downloads'), 2);
  Result := OldCopies;
end;

function CockpitRunning: Boolean;
var
  Code: Integer;
begin
  Result := Exec(ExpandConstant('{cmd}'), '/C tasklist /FI "IMAGENAME eq cockpit.exe" /NH | find /I "cockpit.exe" >NUL',
    '', SW_HIDE, ewWaitUntilTerminated, Code) and (Code = 0);
end;

// PrepareToInstall stops a running cockpit, whichever copy it runs from, and removes the old copies.
// Stopping it ends the agents in its panes, so setup asks first; a silent install goes ahead.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code, I: Integer;
  List: string;
  Old: TStringList;
begin
  Result := '';
  List := '';
  if CockpitRunning then
  begin
    if SuppressibleMsgBox('Agent Cockpit is running. Setup has to stop it, and any agent running in its panes will end.' + #13#10#13#10 +
      'Stop it now?', mbConfirmation, MB_YESNO, IDYES) <> IDYES then
    begin
      Result := 'Close Agent Cockpit, then run setup again.';
      exit;
    end;
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/IM cockpit.exe /F /T', '', SW_HIDE, ewWaitUntilTerminated, Code);
    Sleep(500);
  end;

  Old := FindOldCopies;
  try
    if Old.Count = 0 then exit;
    for I := 0 to Old.Count - 1 do List := List + #13#10 + '  ' + Old[I];
    if SuppressibleMsgBox('Older copies of cockpit were found:' + #13#10 + List + #13#10#13#10 +
      'Remove them, so only the version being installed runs?', mbConfirmation, MB_YESNO, IDYES) = IDYES then
      for I := 0 to Old.Count - 1 do
        if not DeleteFile(Old[I]) then
          Log('could not remove ' + Old[I]);
  finally
    Old.Free;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then AddToPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then RemoveFromPath(ExpandConstant('{app}'));
end;
