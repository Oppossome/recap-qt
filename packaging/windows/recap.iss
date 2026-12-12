; Recap's Windows installer (docs/03-windows, section 09), for Inno Setup 7.
; package.ps1 gathers the files and runs this with Version and Stage (that folder) defined.
;
; Per user, into %LOCALAPPDATA%\Programs\Recap: no administrator rights. An update first
; asks the running Recap to quit, because Windows cannot replace a running program. The
; uninstaller removes the program and its login entry; settings, history and captures stay.

#ifndef Version
  #error Define Version, e.g. --define=Version=0.1.0
#endif
#ifndef Stage
  #error Define Stage: the folder package.ps1 gathered
#endif

[Setup]
AppId=org.recap.Recap
AppName=Recap
AppVersion={#Version}
AppPublisherURL=https://github.com/Oppossome/recap-qt
DefaultDirName={userpf}\Recap
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
WizardStyle=modern
Compression=lzma2/max
SolidCompression=yes
UninstallDisplayName=Recap
UninstallDisplayIcon={app}\recap.exe
; Recap is asked to quit in PrepareToInstall below, not closed by the Restart Manager.
CloseApplications=no
RestartApplications=no

[Messages]
FinishedLabel=Recap is installed. It lives in the notification area of the taskbar: Windows 11 may put its icon in the overflow menu, behind the arrow, from where it can be dragged onto the taskbar.

[InstallDelete]
; What an older version installed, so that none of its DLLs, Qt plugins or QML modules is left
; for the new ones to trip over: every DLL, and every folder this version has.
Type: files; Name: "{app}\*.dll"
#define Found
#define Folder
#sub DeleteFolder
  #define public Name FindGetFileName(Folder)
  #if Name != "." && Name != ".." && DirExists(Stage + "\" + Name)
Type: filesandordirs; Name: "{app}\{#Name}"
  #endif
#endsub
#for {Folder = Found = FindFirst(Stage + "\*", faDirectory); Found; Found = FindNext(Folder)} DeleteFolder
#if Folder
  #expr FindClose(Folder)
#endif

[Files]
Source: "{#Stage}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
; Without arguments Recap starts, or wakes the running one, and opens the Capture menu.
Name: "{autoprograms}\Recap"; Filename: "{app}\recap.exe"

[Run]
Filename: "{app}\recap.exe"; Parameters: "daemon"; Description: "Start Recap"; Flags: postinstall nowait skipifsilent

[UninstallRun]
; Waits until the running Recap, if any, has quit.
Filename: "{app}\recap.exe"; Parameters: "quit"; Flags: runhidden waituntilterminated; RunOnceId: "QuitRecap"

[Code]
const
  RunKey = 'Software\Microsoft\Windows\CurrentVersion\Run';
  { Where Task Manager records startup apps the user turned off. }
  ApprovedKey = 'Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run';

{ Held by the running Recap (instance.rs), which RECAP_INSTANCE renames for tests. }
function RecapMutex: String;
begin
  Result := GetEnv('RECAP_INSTANCE');
  if Result = '' then
    Result := 'org.recap.Recap';
  Result := 'Local\' + Result;
end;

{ An update: ask the running Recap to quit before its files are replaced. }
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Exe: String;
  Code: Integer;
begin
  Result := '';
  Exe := ExpandConstant('{app}\recap.exe');
  if not (CheckForMutexes(RecapMutex) and FileExists(Exe)) then
    Exit;
  if SuppressibleMsgBox('Recap is running. Setup will quit it first, which ends a recording in progress.',
      mbConfirmation, MB_OKCANCEL, IDOK) <> IDOK then
  begin
    Result := 'Recap is still running. Quit it from its icon in the notification area, then run Setup again.';
    Exit;
  end;
  Exec(Exe, 'quit', '', SW_HIDE, ewWaitUntilTerminated, Code);
  if CheckForMutexes(RecapMutex) then
    Result := 'Recap did not quit. Quit it from its icon in the notification area, then run Setup again.';
end;

{ Remove the login entry, if it starts this copy of Recap. }
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Command: String;
begin
  if (CurUninstallStep = usPostUninstall) and
    RegQueryStringValue(HKCU, RunKey, 'Recap', Command) and
    (Pos(Lowercase(ExpandConstant('"{app}\recap.exe"')), Lowercase(Command)) = 1) then
  begin
    RegDeleteValue(HKCU, RunKey, 'Recap');
    RegDeleteValue(HKCU, ApprovedKey, 'Recap');
  end;
end;
