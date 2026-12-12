<#
.SYNOPSIS
Fetch what Recap needs to build and run on Windows: the counterpart of shell.nix.

.DESCRIPTION
Qt, FFmpeg, Tesseract and its English data, the Inter and JetBrains Mono fonts, and Inno Setup
(which builds the installer) go into one folder. Nothing is installed outside it, except that
vcpkg keeps its build cache in %LOCALAPPDATA%\vcpkg. Versions are pinned and downloads are
checked against their hashes. What is there already is kept, so running the script again is
quick. Tesseract is built from source: the first run takes about half an hour.

Needed first: Rust, Git, and the Visual Studio 2022 Build Tools with the C++ workload.

Then, in each new shell, from the repository root:

    . $env:LOCALAPPDATA\recap-dev\env.ps1          # PowerShell
    . "$LOCALAPPDATA/recap-dev/env.sh"             # Git Bash
    cargo run

On GitHub Actions it sets the same variables for the steps that follow.

.PARAMETER Dir
Where to put it all.
#>
param(
    [string]$Dir = (Join-Path $env:LOCALAPPDATA 'recap-dev')
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'common.ps1')
$Dir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Dir)

# ----- Pins -------------------------------------------------------------------------------

# Qt, from the Qt installer's own packages. The folder names carry the version and change with it;
# keep in step with Linux (nix/, the KDE runtime in packaging/flatpak/).
$QtVersion = '6.11.3'
$QtRepo = 'https://download.qt.io/online/qtsdkrepository/windows_x86/desktop/qt6_6113/qt6_6113_msvc2022_64'
$QtBuild = '6.11.3-0-202610220312'
$QtSystem = '-Windows-Windows_11_24H2-MSVC2022-Windows-Windows_11_24H2-X86_64.7z'
$QtMain = 'qt.qt6.6113.win64_msvc2022_64'
$QtAddons = 'qt.qt6.6113.addons'
# Package and SHA-256. d3dcompiler goes into bin\: its archive has no folder.
$QtPackages = @(
    @("$QtMain/${QtBuild}qtbase$QtSystem", '68be61b613b963daf206834fdcc57dd3b84baff3082e50679e5846ca4a7a8b86', '.'),
    @("$QtMain/${QtBuild}qtsvg$QtSystem", 'e8c789e1a059601dd82114dd9560952891e7c8e94e1cb291166eb61d74800353', '.'),
    @("$QtMain/${QtBuild}qtdeclarative$QtSystem", '7c1bb872495144f154d24931b0b58f817defbfd4099b0ac99372062bdfd2ac81', '.'),
    @("$QtMain/${QtBuild}qttools$QtSystem", 'b519f552424d8c748ed37c6b3a7615d29a1e3920383ee8ccf9b2066998341c2c', '.'),
    @("$QtMain/${QtBuild}d3dcompiler_47-x64.7z", 'be4292719fe0930c988236972bca7f5926db1342e1c85b247e1cef87b903fc9a', 'bin'),
    @("$QtAddons.qtmultimedia.win64_msvc2022_64/${QtBuild}qtmultimedia$QtSystem", '344fb1b0185ab810cfc247dabd1470d14e23999e6861f3a7e62d217fa6ec5fc5', '.'),
    @("$QtAddons.qtshadertools.win64_msvc2022_64/${QtBuild}qtshadertools$QtSystem", 'dd2bfa173037be6c1c5b6e4a3c1b27b19c2c3422b21ff0addc625f5c21cd407f', '.')
)

# FFmpeg: a month-end build, which are kept for about two years.
$FfmpegName = 'ffmpeg-n9.1-7-gb19b76de55-win64-gpl-9.1'
$FfmpegUrl = "https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/$FfmpegName.zip"
$FfmpegHash = '9eed0a1d7afe36f2ecb44c03104a545c62ef87cc017f7d862ea18bffe0204a14'

# vcpkg's port list decides Tesseract's version, and its dependencies'.
$VcpkgTag = '2026.10.16'
$VcpkgCommit = '9eec002df1cd109f8f104cd966a763daf9751489'
$Triplet = 'x64-windows-release'

# The same English data as Nix and Flatpak.
$EngUrl = 'https://github.com/tesseract-ocr/tessdata/raw/4.1.0/eng.traineddata'
$EngHash = 'daa0c97d651c19fba3b25e81317cd697e9908c8208090c94c3905381c23fc047'

# The fonts Theme.qml asks for, which Windows lacks (the installer bundles the same files).
$InterVersion = '4.1'
$InterUrl = "https://github.com/rsms/inter/releases/download/v$InterVersion/Inter-$InterVersion.zip"
$InterHash = '9883fdd4a49d4fb66bd8177ba6625ef9a64aa45899767dde3d36aa425756b11e'
$MonoVersion = '2.304'
$MonoUrl = "https://github.com/JetBrains/JetBrainsMono/releases/download/v$MonoVersion/JetBrainsMono-$MonoVersion.zip"
$MonoHash = '6f6376c6ed2960ea8a963cd7387ec9d76e3f629125bc33d1fdcd7eb7012f7bbf'

# Inno Setup, which builds the installer (package.ps1).
$InnoVersion = '7.1.1'
$InnoUrl = "https://github.com/jrsoftware/issrc/releases/download/is-$($InnoVersion.Replace('.', '_'))/innosetup-$InnoVersion-x64.exe"
$InnoHash = '8a5a6711c3766a6e5fb74f280ba0e3551e719ce94538d901fdbd1f8f9920b3f0'

$Qt = Join-Path $Dir "qt-$QtVersion"
$Ffmpeg = Join-Path $Dir $FfmpegName
$Vcpkg = Join-Path $Dir "vcpkg-$VcpkgTag"
$Tesseract = Join-Path $Dir "tesseract-vcpkg-$VcpkgTag"
$Tessdata = Join-Path $Dir 'tessdata-4.1.0'
$Fonts = Join-Path $Dir "fonts-inter-$InterVersion-jbm-$MonoVersion"
$Inno = Join-Path $Dir "innosetup-$InnoVersion"

# ----- Helpers ----------------------------------------------------------------------------

# Windows' own curl and tar (which reads 7z and zip), not Git's.
$Curl = Join-Path $env:SystemRoot 'System32\curl.exe'
$Tar = Join-Path $env:SystemRoot 'System32\tar.exe'

function Get-Checked([string]$Url, [string]$Hash, [string]$File) {
    & $Curl --fail --silent --show-error --location --retry 3 --output $File $Url
    Assert-Ran "Downloading $Url"
    $got = (Get-FileHash -Algorithm SHA256 $File).Hash
    if ($got -ne $Hash) {
        Remove-Item $File
        throw "$Url has SHA-256 $got, not $Hash"
    }
}

# Make $Path with $Make, which fills the folder it is given. It only gets its real name once
# complete, so a run that was interrupted starts that part again.
function Install-Part([string]$Name, [string]$Path, [scriptblock]$Make) {
    if (Test-Path $Path) {
        Write-Host "$Name is there: $Path"
        return
    }
    Write-Host "Getting $Name"
    $partial = "$Path.partial"
    if (Test-Path $partial) { Remove-Item -Recurse -Force $partial }
    New-Folder $partial
    & $Make $partial
    Move-Item $partial $Path
}

# ----- What has to be there already ---------------------------------------------------------

$cargoBin = $null
if (-not (Get-Command cargo -ErrorAction SilentlyContinue)) {
    # A Rust of its own in $Dir.
    $cargoBin = Join-Path $Dir 'cargo\bin'
    if (-not (Test-Path (Join-Path $cargoBin 'cargo.exe'))) {
        throw 'Rust is missing. Install it from https://rustup.rs, then run this again in a new shell.'
    }
}
if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
    throw 'Git is missing. Install it from https://git-scm.com, then run this again in a new shell.'
}
if (-not (Find-Msvc)) {
    throw ('The C++ build tools are missing. Install "Build Tools for Visual Studio 2022" with ' +
        '"Desktop development with C++" from https://visualstudio.microsoft.com/downloads/.')
}

# ----- Fetch --------------------------------------------------------------------------------

New-Folder $Dir

Install-Part "Qt $QtVersion" $Qt {
    param($into)
    $archive = Join-Path $Dir 'qt-package.7z'
    foreach ($package in $QtPackages) {
        Write-Host "  $($package[0].Split('/')[1])"
        Get-Checked "$QtRepo/$($package[0])" $package[1] $archive
        $to = Join-Path $into $package[2]
        New-Folder $to
        & $Tar -xf $archive -C $to
        Assert-Ran "Unpacking $($package[0])"
    }
    Remove-Item $archive
}

Install-Part 'FFmpeg' $Ffmpeg {
    param($into)
    $archive = Join-Path $Dir 'ffmpeg.zip'
    Get-Checked $FfmpegUrl $FfmpegHash $archive
    & $Tar -xf $archive -C $into --strip-components 1
    Assert-Ran 'Unpacking FFmpeg'
    Remove-Item $archive
}

Install-Part 'Tesseract' $Tesseract {
    param($into)
    Install-Part "vcpkg $VcpkgTag" $Vcpkg {
        param($into)
        & git -c advice.detachedHead=false clone --quiet --depth 1 --branch $VcpkgTag `
            https://github.com/microsoft/vcpkg.git $into
        Assert-Ran 'Cloning vcpkg'
        $commit = & git -C $into rev-parse HEAD
        if ($commit -ne $VcpkgCommit) { throw "vcpkg $VcpkgTag is $commit, not $VcpkgCommit" }
        & (Join-Path $into 'bootstrap-vcpkg.bat') -disableMetrics
        Assert-Ran "vcpkg's bootstrap"
    }
    & (Join-Path $Vcpkg 'vcpkg.exe') install "tesseract:$Triplet" "--host-triplet=$Triplet" `
        "--vcpkg-root=$Vcpkg" "--x-install-root=$into" --clean-after-build
    Assert-Ran 'Building Tesseract'
}

Install-Part 'English text data' $Tessdata {
    param($into)
    Get-Checked $EngUrl $EngHash (Join-Path $into 'eng.traineddata')
}

Install-Part 'Fonts' $Fonts {
    param($into)
    $archive = Join-Path $Dir 'fonts.zip'
    $inter = Join-Path $into 'inter'
    $mono = Join-Path $into 'jetbrains-mono'
    New-Folder $inter
    New-Folder $mono
    Get-Checked $InterUrl $InterHash $archive
    & $Tar -xf $archive -C $inter InterVariable.ttf InterVariable-Italic.ttf LICENSE.txt
    Assert-Ran 'Unpacking Inter'
    Get-Checked $MonoUrl $MonoHash $archive
    # Both variable fonts: upright and italic.
    & $Tar -xf $archive -C $mono --strip-components 2 'fonts/variable/*.ttf'
    Assert-Ran 'Unpacking JetBrains Mono'
    & $Tar -xf $archive -C $mono OFL.txt
    Assert-Ran 'Unpacking JetBrains Mono''s licence'
    Remove-Item $archive
}

Install-Part "Inno Setup $InnoVersion" $Inno {
    param($into)
    $setup = Join-Path $Dir 'innosetup.exe'
    Get-Checked $InnoUrl $InnoHash $setup
    # Portable: no uninstaller, and not listed under installed apps.
    $run = Start-Process -FilePath $setup -Wait -PassThru -ArgumentList @(
        '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/CURRENTUSER', '/PORTABLE=1',
        "/DIR=`"$into`"")
    if ($run.ExitCode -ne 0) { throw "Installing Inno Setup failed (exit code $($run.ExitCode))" }
    Remove-Item $setup
}

# ----- Environment --------------------------------------------------------------------------

$vars = [ordered]@{
    QMAKE               = Join-Path $Qt 'bin\qmake.exe'
    RECAP_FONTS         = $Fonts
    RECAP_TESSERACT_LIB = Join-Path $Tesseract "$Triplet\lib"
    TESSDATA_PREFIX     = $Tessdata
}
$paths = @((Join-Path $Qt 'bin'), (Join-Path $Ffmpeg 'bin'), (Join-Path $Tesseract "$Triplet\bin"), $Inno)
if ($cargoBin) {
    $vars['CARGO_HOME'] = Join-Path $Dir 'cargo'
    if (Test-Path (Join-Path $Dir 'rustup')) { $vars['RUSTUP_HOME'] = Join-Path $Dir 'rustup' }
    $paths += $cargoBin
}
foreach ($path in @($vars.Values) + $paths) {
    if (-not (Test-Path $path)) { throw "$path should be there now, but is not" }
}

# Without a byte-order mark, which Bash would trip over.
function Write-Lines([string]$File, [string[]]$Lines) {
    $utf8 = New-Object System.Text.UTF8Encoding $false
    [IO.File]::WriteAllText($File, ($Lines -join "`n") + "`n", $utf8)
}
function Format-Quoted([string]$Text, [string]$Escaped) {
    "'" + $Text.Replace("'", $Escaped) + "'"
}

$ps1 = @('# Written by packaging/windows/setup.ps1.')
# Windows PowerShell reads a script without that mark in the system's 8-bit encoding: say paths
# relative to the script, so a user name with an accent does not break them.
foreach ($name in $vars.Keys) {
    $rel = $vars[$name].Substring($Dir.TrimEnd('\').Length)
    $ps1 += "`$env:$name = `$PSScriptRoot + $(Format-Quoted $rel "''")"
}
foreach ($path in $paths) {
    $rel = $path.Substring($Dir.TrimEnd('\').Length)
    $ps1 += "`$env:Path = `$PSScriptRoot + $(Format-Quoted ($rel + ';') "''") + `$env:Path"
}
Write-Lines (Join-Path $Dir 'env.ps1') $ps1

$sh = @('# Written by packaging/windows/setup.ps1. For Git Bash.')
foreach ($name in $vars.Keys) {
    $sh += "export $name=$(Format-Quoted $vars[$name] "'\''")"
}
foreach ($path in $paths) {
    $sh += "PATH=`$(cygpath -u $(Format-Quoted $path "'\''")):`$PATH"
}
$sh += 'export PATH'
Write-Lines (Join-Path $Dir 'env.sh') $sh

if ($env:GITHUB_ENV) {
    $utf8 = New-Object System.Text.UTF8Encoding $false
    foreach ($name in $vars.Keys) {
        [IO.File]::AppendAllText($env:GITHUB_ENV, "$name=$($vars[$name])`n", $utf8)
    }
    foreach ($path in $paths) {
        [IO.File]::AppendAllText($env:GITHUB_PATH, "$path`n", $utf8)
    }
}

Write-Host ''
Write-Host 'Ready. In each new shell, first run:'
Write-Host "    . $(Format-Quoted (Join-Path $Dir 'env.ps1') "''")"
