; Inno Setup script for the recap-qt Windows installer. Built by
; .github/workflows/release.yml:
;   iscc /DAppVersion=1.2.3 /DSourceDir=dist\windows\recap-qt packaging\windows\recap-qt.iss
; SourceDir holds recap-qt.exe with the Qt DLLs and plugins from windeployqt.

#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef SourceDir
  #define SourceDir "..\..\dist\windows\recap-qt"
#endif

#define AppName "recap-qt"
#define AppExe "recap-qt.exe"
; Must match valueName in internal/platform/autostart/autostart_windows.go.
#define RunValue "recap-qt"

[Setup]
AppId={{6F1D3C1E-6A57-4B8E-9B6A-0E5C2F7D9A41}
AppName={#AppName}
AppVersion={#AppVersion}
AppPublisher=Oppossome
AppPublisherURL=https://github.com/Oppossome/recap-qt
AppSupportURL=https://github.com/Oppossome/recap-qt/issues
DefaultDirName={localappdata}\Programs\{#AppName}
DefaultGroupName={#AppName}
DisableProgramGroupPage=yes
; Per-user install by default; the dialog offers an all-users install.
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\..\dist
OutputBaseFilename=recap-qt_{#AppVersion}_windows_amd64_setup
SetupIconFile=recap-qt.ico
UninstallDisplayIcon={app}\{#AppExe}
LicenseFile=..\..\LICENSE
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes

[Tasks]
Name: autostart; Description: "Start {#AppName} when I log in"; GroupDescription: "Startup:"

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\{#AppName}"; Filename: "{app}\{#AppExe}"; Parameters: "daemon"

[Registry]
; The same Run value Settings > "Start recap-qt when I log in" writes.
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "{#RunValue}"; ValueData: """{app}\{#AppExe}"" daemon"; Tasks: autostart; Flags: uninsdeletevalue

[Run]
Filename: "{app}\{#AppExe}"; Parameters: "daemon"; Description: "Start {#AppName} now"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Stop a running daemon so its executable can be removed.
Filename: "{app}\{#AppExe}"; Parameters: "quit"; Flags: runhidden waituntilterminated; RunOnceId: "QuitDaemon"

[Code]
// Stops a running daemon before files are replaced on upgrade.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
  Exe: String;
begin
  Exe := ExpandConstant('{app}\{#AppExe}');
  if FileExists(Exe) then
    Exec(Exe, 'quit', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Result := '';
end;

// Removes the Run value even when Settings wrote it instead of the installer.
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Run', '{#RunValue}');
end;
