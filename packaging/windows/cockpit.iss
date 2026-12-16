; Windows installer for cockpit: per user (no administrator), with a Start menu shortcut, an optional
; desktop one, cockpit on the user's PATH and an uninstaller listed in Settings › Apps.
; Built by the release workflow: iscc /DAppVersion=<tag> /DArch=<amd64|arm64> /DSourceDir=<dir> cockpit.iss

#define AppGuid "6F3D2B1E-8C4A-4E7B-9A51-2C0D7E4B9F18"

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
AppId={{{#AppGuid}}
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

// Before this installer, cockpit came as a zip: people ran cockpit.exe from wherever they unpacked it
// (Downloads, the desktop, Documents, a tools folder) or put it on their PATH, and pinned or made
// shortcuts to it. Setup cannot replace those copies, so it looks for them, for shortcuts that open
// them, and for any other Agent Cockpit listed in Settings › Apps, and offers to remove them all:
// otherwise searching for cockpit in the Start menu, or a pinned shortcut, keeps opening an old one,
// and an old pane server keeps running the panes.
const
  ReparsePoint = $400; // FILE_ATTRIBUTE_REPARSE_POINT: a junction such as My Music, never followed

var
  OldCopies, OldShortcuts, OldUninstallers, OldNames: TStringList;

function OurCockpit: string;
begin
  Result := ExpandConstant('{app}\cockpit.exe');
end;

procedure AddIfCockpitFile(F: string);
begin
  F := RemoveQuotes(Trim(F));
  if (F = '') or (CompareText(ExtractFileName(F), 'cockpit.exe') <> 0) then exit;
  if (CompareText(F, OurCockpit) <> 0) and FileExists(F) and (OldCopies.IndexOf(F) < 0) then
    OldCopies.Add(F);
end;

procedure AddIfCockpit(Dir: string);
begin
  Dir := RemoveQuotes(Trim(Dir));
  if Dir = '' then exit;
  AddIfCockpitFile(AddBackslash(Dir) + 'cockpit.exe');
end;

procedure AddFromPath(Paths: string);
var
  P: Integer;
begin
  Paths := Paths + ';';
  P := Pos(';', Paths);
  while P > 0 do
  begin
    AddIfCockpit(Copy(Paths, 1, P - 1));
    Delete(Paths, 1, P);
    P := Pos(';', Paths);
  end;
end;

// ExpandEnv expands %NAME% in a PATH read from the registry, which keeps them unexpanded.
function ExpandEnv(S: string): string;
var
  A, B: Integer;
  Name: string;
begin
  Result := '';
  A := Pos('%', S);
  while A > 0 do
  begin
    Result := Result + Copy(S, 1, A - 1);
    Delete(S, 1, A);
    B := Pos('%', S);
    if B = 0 then
    begin
      Result := Result + '%';
      break;
    end;
    Name := Copy(S, 1, B - 1);
    Delete(S, 1, B);
    Result := Result + GetEnv(Name);
    A := Pos('%', S);
  end;
  Result := Result + S;
end;

procedure AddFromRegistryPath(Root: Integer; Key: string);
var
  Paths: string;
begin
  if RegQueryStringValue(Root, Key, 'Path', Paths) then AddFromPath(ExpandEnv(Paths));
end;

// AddFromFolder looks for cockpit.exe in Dir and the folders under it, Depth levels down.
procedure AddFromFolder(Dir: string; Depth: Integer);
var
  R: TFindRec;
begin
  if (Dir = '') or not DirExists(Dir) then exit;
  AddIfCockpit(Dir);
  if (Depth = 0) or not FindFirst(AddBackslash(Dir) + '*', R) then exit;
  try
    repeat
      if (R.Attributes and FILE_ATTRIBUTE_DIRECTORY <> 0) and (R.Attributes and ReparsePoint = 0) and
        (R.Name <> '.') and (R.Name <> '..') then
        AddFromFolder(AddBackslash(Dir) + R.Name, Depth - 1);
    until not FindNext(R);
  finally
    FindClose(R);
  end;
end;

// ShortcutCockpit is the cockpit.exe a shortcut opens, directly or through conhost.exe as the Start
// menu shortcut does, or '' when it opens something else or cannot be read.
function ShortcutCockpit(Lnk: string): string;
var
  Shell, Link: Variant;
  Target, Args: string;
  P: Integer;
begin
  Result := '';
  try
    Shell := CreateOleObject('WScript.Shell');
    Link := Shell.CreateShortcut(Lnk);
    Target := Link.TargetPath;
    Args := Link.Arguments;
  except
    exit;
  end;
  Args := Trim(Args);
  if CompareText(ExtractFileName(Target), 'cockpit.exe') = 0 then
    Result := Target
  else if (CompareText(ExtractFileName(Target), 'conhost.exe') = 0) and (Pos('COCKPIT.EXE', Uppercase(Args)) > 0) then
  begin
    if Copy(Args, 1, 1) = '"' then
    begin
      Delete(Args, 1, 1);
      P := Pos('"', Args);
    end
    else
      P := Pos(' ', Args + ' ');
    Result := Copy(Args, 1, P - 1);
  end;
end;

// AddShortcuts looks for shortcuts in Dir, Depth levels down, that open a cockpit other than this one.
procedure AddShortcuts(Dir: string; Depth: Integer);
var
  R: TFindRec;
  F, Target: string;
begin
  if (Dir = '') or not DirExists(Dir) or not FindFirst(AddBackslash(Dir) + '*', R) then exit;
  try
    repeat
      F := AddBackslash(Dir) + R.Name;
      if (R.Name = '.') or (R.Name = '..') then
      else if R.Attributes and FILE_ATTRIBUTE_DIRECTORY <> 0 then
      begin
        if Depth > 0 then AddShortcuts(F, Depth - 1);
      end
      else if CompareText(ExtractFileExt(R.Name), '.lnk') = 0 then
      begin
        Target := ShortcutCockpit(F);
        if (Target <> '') and (CompareText(RemoveQuotes(Target), OurCockpit) <> 0) and (OldShortcuts.IndexOf(F) < 0) then
        begin
          OldShortcuts.Add(F);
          AddIfCockpitFile(Target);
        end;
      end;
    until not FindNext(R);
  finally
    FindClose(R);
  end;
end;

// AddUninstallers finds other installs of Agent Cockpit in Settings › Apps: any entry but this one's
// whose name says Agent Cockpit or whose folder holds a cockpit.exe.
procedure AddUninstallers(Root: Integer);
var
  Keys: TArrayOfString;
  I: Integer;
  Base, Name, Loc, Cmd, Quiet: string;
begin
  Base := 'Software\Microsoft\Windows\CurrentVersion\Uninstall';
  if not RegGetSubkeyNames(Root, Base, Keys) then exit;
  for I := 0 to GetArrayLength(Keys) - 1 do
  begin
    if CompareText(Keys[I], '{{#AppGuid}}_is1') = 0 then continue;
    Name := '';
    Loc := '';
    RegQueryStringValue(Root, Base + '\' + Keys[I], 'DisplayName', Name);
    RegQueryStringValue(Root, Base + '\' + Keys[I], 'InstallLocation', Loc);
    if (Pos('AGENT COCKPIT', Uppercase(Name)) = 0) and
      ((Loc = '') or not FileExists(AddBackslash(RemoveQuotes(Loc)) + 'cockpit.exe')) then continue;
    if Loc <> '' then AddIfCockpit(Loc);
    Cmd := '';
    if RegQueryStringValue(Root, Base + '\' + Keys[I], 'QuietUninstallString', Quiet) and (Quiet <> '') then
      Cmd := Quiet
    else if RegQueryStringValue(Root, Base + '\' + Keys[I], 'UninstallString', Cmd) and
      (Pos('UNINS', Uppercase(ExtractFileName(RemoveQuotes(Cmd)))) = 1) then
      Cmd := Cmd + ' /VERYSILENT /SUPPRESSMSGBOXES /NORESTART'
    else
      Cmd := '';
    if Name = '' then Name := Keys[I];
    OldNames.Add(Name);
    OldUninstallers.Add(Cmd);
  end;
end;

procedure FindOldCopies;
begin
  OldCopies := TStringList.Create;
  OldShortcuts := TStringList.Create;
  OldUninstallers := TStringList.Create;
  OldNames := TStringList.Create;
  AddUninstallers(HKCU);
  AddUninstallers(HKLM32);
  if IsWin64 then AddUninstallers(HKLM64);
  // The PATH setup was started with, and the ones saved for the user and the machine, which a terminal
  // opened later uses.
  AddFromPath(GetEnv('PATH'));
  AddFromRegistryPath(HKCU, 'Environment');
  AddFromRegistryPath(HKLM, 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment');
  // Where a zip was usually unpacked. Unpacking with Explorer adds a folder named after the zip, and
  // the zip holds a folder of its own: two levels under the place it was unpacked to.
  AddFromFolder(ExpandConstant('{%USERPROFILE}\Downloads'), 3);
  AddFromFolder(ExpandConstant('{userdesktop}'), 3);
  AddFromFolder(ExpandConstant('{userdocs}'), 3);
  AddFromFolder(ExpandConstant('{%USERPROFILE}'), 2);
  AddFromFolder(ExpandConstant('{%USERPROFILE}\bin'), 2);
  AddFromFolder(ExpandConstant('{%USERPROFILE}\scoop\apps'), 3);
  AddFromFolder(ExpandConstant('{localappdata}\Programs'), 2);
  AddFromFolder(ExpandConstant('{localappdata}\Microsoft\WindowsApps'), 0);
  AddFromFolder(ExpandConstant('{commonpf}'), 2);
  if IsWin64 then AddFromFolder(ExpandConstant('{commonpf32}'), 2);
  AddFromFolder(ExpandConstant('{sd}\tools'), 2);
  // Shortcuts are what a Start menu search, the desktop and the taskbar open.
  AddShortcuts(ExpandConstant('{userprograms}'), 3);
  AddShortcuts(ExpandConstant('{commonprograms}'), 3);
  AddShortcuts(ExpandConstant('{userdesktop}'), 0);
  AddShortcuts(ExpandConstant('{commondesktop}'), 0);
  AddShortcuts(ExpandConstant('{userappdata}\Microsoft\Internet Explorer\Quick Launch'), 2);
end;

function Running(Image: string): Boolean;
var
  Code: Integer;
begin
  Result := Exec(ExpandConstant('{cmd}'), '/C tasklist /FI "IMAGENAME eq ' + Image + '" /NH | find /I "' + Image + '" >NUL',
    '', SW_HIDE, ewWaitUntilTerminated, Code) and (Code = 0);
end;

procedure RemoveFile(F: string; Failed: TStringList);
begin
  if FileExists(F) and not DeleteFile(F) then
  begin
    Log('could not remove ' + F);
    Failed.Add(F);
  end;
end;

// RemoveOld runs the other installs' uninstallers, then removes the copies and shortcuts left, the
// cockpit-todo-server.exe next to each copy included. It returns what could not be removed.
function RemoveOld: string;
var
  I, Code: Integer;
  Failed: TStringList;
begin
  Failed := TStringList.Create;
  try
    for I := 0 to OldUninstallers.Count - 1 do
      if OldUninstallers[I] = '' then
        Failed.Add(OldNames[I] + ' (remove it in Settings > Apps)')
      else if not Exec(ExpandConstant('{cmd}'), '/C "' + OldUninstallers[I] + '"', '', SW_HIDE, ewWaitUntilTerminated, Code) or (Code <> 0) then
        Log('the uninstaller of ' + OldNames[I] + ' ended with ' + IntToStr(Code));
    for I := 0 to OldCopies.Count - 1 do
    begin
      RemoveFile(OldCopies[I], Failed);
      RemoveFile(ExtractFilePath(OldCopies[I]) + 'cockpit-todo-server.exe', Failed);
    end;
    for I := 0 to OldShortcuts.Count - 1 do RemoveFile(OldShortcuts[I], Failed);
    Result := '';
    for I := 0 to Failed.Count - 1 do Result := Result + #13#10 + '  ' + Failed[I];
  finally
    Failed.Free;
  end;
end;

// PrepareToInstall stops a running cockpit, whichever copy it runs from, and removes the old copies.
// Stopping it ends the agents in its panes, so setup asks first; a silent install goes ahead.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code, I: Integer;
  List, Left: string;
begin
  Result := '';
  if Running('cockpit.exe') then
  begin
    if SuppressibleMsgBox('Agent Cockpit is running. Setup has to stop it, and any agent running in its panes will end.' + #13#10#13#10 +
      'Stop it now?', mbConfirmation, MB_YESNO, IDYES) <> IDYES then
    begin
      Result := 'Close Agent Cockpit, then run setup again.';
      exit;
    end;
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/IM cockpit.exe /F /T', '', SW_HIDE, ewWaitUntilTerminated, Code);
  end;
  if Running('cockpit-todo-server.exe') then
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/IM cockpit-todo-server.exe /F /T', '', SW_HIDE, ewWaitUntilTerminated, Code);
  Sleep(500);

  FindOldCopies;
  try
    if OldNames.Count + OldCopies.Count + OldShortcuts.Count = 0 then exit;
    List := '';
    for I := 0 to OldNames.Count - 1 do List := List + #13#10 + '  ' + OldNames[I] + ' (installed)';
    for I := 0 to OldCopies.Count - 1 do List := List + #13#10 + '  ' + OldCopies[I];
    for I := 0 to OldShortcuts.Count - 1 do List := List + #13#10 + '  ' + OldShortcuts[I] + ' (shortcut)';
    if SuppressibleMsgBox('Other copies of cockpit were found:' + #13#10 + List + #13#10#13#10 +
      'Remove them, so searching for cockpit and every shortcut open only the version being installed?',
      mbConfirmation, MB_YESNO, IDYES) <> IDYES then exit;
    Left := RemoveOld;
    if Left <> '' then
      SuppressibleMsgBox('These could not be removed, so remove them by hand:' + Left, mbInformation, MB_OK, IDOK);
  finally
    OldCopies.Free;
    OldShortcuts.Free;
    OldUninstallers.Free;
    OldNames.Free;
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
