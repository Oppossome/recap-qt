<#
.SYNOPSIS
Smoke test Recap's Windows installer (docs/03-windows, section 10): the counterpart of
packaging/smoke-test.sh.

.DESCRIPTION
Installs silently into a scratch folder, then checks that the installed Recap runs on its own
files: the daemon starts, a second one is refused, launching again reaches it, Launch at login
points at it, installing again quits it first, and `quit` ends it. A recording made with the
bundled FFmpeg comes out. Then it uninstalls silently and checks that the program and its login
entry are gone while its settings stay.

Nothing set up for development is used: PATH is cut down to Windows' own folders, and the
variables setup.ps1 sets are removed. Recap runs under a private instance name (RECAP_INSTANCE)
with scratch settings, no tray icon and no shortcuts, so a Recap already running is not
disturbed. It does write and remove the real Launch at login entry, so it refuses to run where
Recap is installed.

.PARAMETER Setup
The installer, from package.ps1.
#>
param(
    [Parameter(Mandatory)] [string]$Setup
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'common.ps1')
$Setup = (Resolve-Path $Setup).Path

$RunKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$Uninstall = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.recap.Recap_is1'
$Shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'Recap.lnk'
$Silent = @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART')

function Fail([string]$Why) { throw "smoke test: $Why" }

function Wait-Until([string]$What, [int]$Seconds, [scriptblock]$Done) {
    $deadline = (Get-Date).AddSeconds($Seconds)
    while (-not (& $Done)) {
        if ((Get-Date) -gt $deadline) { Fail "timed out: $What" }
        Start-Sleep -Milliseconds 200
    }
}

function Get-LoginEntry {
    (Get-ItemProperty -Path $RunKey -Name Recap -ErrorAction SilentlyContinue).Recap
}

# Run a program and wait for it: its exit code. Recap is a GUI program, which PowerShell would
# not wait for when called directly.
function Invoke-Waited([string]$File, [string[]]$Arguments) {
    $start = @{ FilePath = $File; Wait = $true; PassThru = $true; NoNewWindow = $true }
    if ($Arguments) { $start.ArgumentList = $Arguments }
    (Start-Process @start).ExitCode
}

if ((Test-Path $Uninstall) -or (Get-LoginEntry)) {
    Fail 'Recap is installed here, or set to start at login: this test would change that'
}

$work = Join-Path ([IO.Path]::GetTempPath()) "recap-smoke-$PID"
$app = Join-Path $work 'Recap'
$recap = Join-Path $app 'recap.exe'
$uninstaller = Join-Path $app 'unins000.exe'
New-Folder (Join-Path $work 'config\Recap')
$video = (Join-Path $work 'Videos').Replace('\', '/')
$settings = @(
    '[general]', 'tray_icon = false', '',
    '[files]', "recordings_dir = `"$video`"", '',
    '[shortcuts]'
) + (@('capture_menu', 'screenshot', 'record', 'grab_text', 'pick_colour', 'history') |
    ForEach-Object { "$_ = `"`"" })
Set-Content -Encoding ascii (Join-Path $work 'config\Recap\settings.toml') $settings

# Only Windows' own folders, and no development settings.
$env:Path = @("$env:SystemRoot\System32", $env:SystemRoot, "$env:SystemRoot\System32\Wbem",
    "$env:SystemRoot\System32\WindowsPowerShell\v1.0") -join ';'
foreach ($name in $DevVariables + @('RECAP_FFMPEG', 'QT_PLUGIN_PATH', 'QML_IMPORT_PATH',
    'QML2_IMPORT_PATH', 'QT_QPA_PLATFORM')) {
    Remove-Item "Env:$name" -ErrorAction SilentlyContinue
}
$instance = "recap-smoke-$PID"
$env:RECAP_INSTANCE = $instance
$env:XDG_CONFIG_HOME = Join-Path $work 'config'
$env:XDG_DATA_HOME = Join-Path $work 'data'
$env:RECAP_BACKEND = 'test'
$env:RECAP_AUDIO = 'silent'
$env:QT_QUICK_BACKEND = 'software'

# The mutex the running Recap holds (instance.rs).
function Test-Running {
    $mutex = $null
    if ([Threading.Mutex]::TryOpenExisting("Local\$instance", [ref]$mutex)) {
        $mutex.Dispose()
        return $true
    }
    $false
}

# Install silently into $app, logging to $work\<Log>.log.
function Install-Recap([string]$Log) {
    $code = Invoke-Waited $Setup ($Silent + @("/DIR=`"$app`"", "/LOG=`"$work\$Log.log`""))
    if ($code -ne 0) { Fail "the installer exited with $code (see $work\$Log.log)" }
}

$daemon = $null
try {
    Write-Host "Installing into $app"
    Install-Recap 'install'
    foreach ($file in 'recap.exe', 'installed.txt', 'ffmpeg.exe', 'ffprobe.exe', 'tesseract55.dll',
        'vcruntime140.dll', 'Qt6Core.dll', 'platforms\qwindows.dll', 'tessdata\eng.traineddata',
        'licenses\README.txt', 'licenses\GPL-3.0.txt', 'licenses\LGPL-3.0.txt', 'unins000.exe') {
        if (-not (Test-Path (Join-Path $app $file))) { Fail "$file was not installed" }
    }
    if (-not (Get-ChildItem (Join-Path $app 'fonts') -Filter *.ttf)) { Fail 'no fonts were installed' }
    if (-not (Test-Path $Shortcut)) { Fail "there is no Start menu entry ($Shortcut)" }

    Write-Host 'Checking the bundled FFmpeg'
    $encoders = & (Join-Path $app 'ffmpeg.exe') -hide_banner -encoders
    if ($LASTEXITCODE -ne 0) { Fail 'ffmpeg.exe does not run' }
    foreach ($encoder in 'libx264', 'libvpx-vp9', 'libopus', 'gif') {
        if (-not ($encoders -match " $encoder ")) { Fail "ffmpeg.exe has no $encoder" }
    }
    & (Join-Path $app 'ffprobe.exe') -version | Out-Null
    if ($LASTEXITCODE -ne 0) { Fail 'ffprobe.exe does not run' }

    Write-Host 'Starting the daemon'
    $daemon = Start-Process -FilePath $recap -ArgumentList 'daemon' -PassThru
    # The first start of a new program: Defender scans every DLL.
    Wait-Until 'the daemon to start' 120 { Test-Running }
    $log = Join-Path $work 'data\Recap\recap.log'
    if (-not (Test-Path $log)) { Fail "the daemon writes no log ($log)" }
    Write-Host 'A second daemon, which must be refused:'
    $code = Invoke-Waited $recap @('daemon')
    if ($code -eq 0) { Fail 'a second daemon was not refused' }
    # Launching again opens the Capture menu in the running one.
    $code = Invoke-Waited $recap @()
    if ($code -ne 0) { Fail "launching again exited with $code" }
    if ($daemon.HasExited) { Fail "the daemon exited with $($daemon.ExitCode)" }
    $wanted = "`"$recap`" daemon"
    Wait-Until 'the login entry' 20 { (Get-LoginEntry) -eq $wanted }

    Write-Host 'Updating while it runs'
    Install-Recap 'update'
    if (-not $daemon.HasExited) { Fail 'the update did not quit the running Recap' }
    $daemon = Start-Process -FilePath $recap -ArgumentList 'daemon' -PassThru
    Wait-Until 'the updated daemon to start' 120 { Test-Running }

    Write-Host 'Quitting'
    $code = Invoke-Waited $recap @('quit')
    if ($code -ne 0) { Fail "quit exited with $code" }
    Wait-Until 'the daemon to exit' 20 { $daemon.HasExited }
    if (Test-Running) { Fail 'the daemon still holds its mutex' }
    $daemon = $null

    Write-Host 'Recording with the bundled FFmpeg'
    $png = Join-Path $work 'record.png'
    $code = Invoke-Waited $recap @('--grab', "`"$png`"", 'record')
    if ($code -ne 0) { Fail "the recording scene exited with $code" }
    if (-not (Get-ChildItem $video -Filter *.mp4 -ErrorAction SilentlyContinue)) {
        Fail 'the recording made no MP4'
    }

    Write-Host 'Uninstalling'
    $code = Invoke-Waited $uninstaller $Silent
    if ($code -ne 0) { Fail "the uninstaller exited with $code" }
    # It finishes from a copy of itself in the temporary folder.
    Wait-Until 'the uninstaller to finish' 60 { -not (Test-Path $recap) -and -not (Test-Path $Uninstall) }
    if (Get-LoginEntry) { Fail 'the login entry is still there' }
    if (Test-Path $Shortcut) { Fail 'the Start menu entry is still there' }
    if (-not (Test-Path (Join-Path $work 'config\Recap\settings.toml'))) { Fail 'the settings were removed' }
    Write-Host 'smoke test: passed'
} finally {
    if ($daemon -and -not $daemon.HasExited) { Stop-Process -Id $daemon.Id -Force }
    # A failure part way: leave nothing installed.
    if (Test-Path $uninstaller) {
        Invoke-Waited $uninstaller $Silent | Out-Null
    }
}
Remove-Item -Recurse -Force $work
