<#
.SYNOPSIS
Build Recap's Windows installer (docs/03-windows, section 09).

.DESCRIPTION
Builds recap.exe in release mode, gathers what it needs to run into one folder, then has Inno
Setup turn that folder into target\package\recap-<version>-x86_64-setup.exe:

    recap.exe, installed.txt     the program, and the marker Launch at login looks for
    Qt6*.dll, qml\, platforms\   what windeployqt picks for the QML in crates\recap-app\qml
    ffmpeg.exe, ffprobe.exe      recording, GIFs and the Trimmer
    tesseract55.dll and others   grab text, with every DLL it loads, and the C++ runtime
    tessdata\, fonts\            English text data; Inter and JetBrains Mono
    licenses\                    Recap's licence and those of everything above

Run it from the repository root once setup.ps1's environment is loaded:

    . $env:LOCALAPPDATA\recap-dev\env.ps1
    packaging\windows\package.ps1

.PARAMETER NoBuild
Package the recap.exe already in target\release.
#>
param(
    [switch]$NoBuild
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'common.ps1')
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$Out = Join-Path $Root 'target\package'
$Stage = Join-Path $Out 'Recap'

function Copy-Into([string]$To, [string[]]$Files) {
    New-Folder $To
    foreach ($file in $Files) {
        if (-not (Test-Path -LiteralPath $file)) { throw "$file is missing" }
        Copy-Item -LiteralPath $file $To
    }
}

# What setup.ps1 set up.
foreach ($name in $DevVariables) {
    if (-not [Environment]::GetEnvironmentVariable($name)) {
        throw "$name is not set: load setup.ps1's env.ps1 first"
    }
}
$QtBin = Split-Path $env:QMAKE
$TesseractBin = Join-Path (Split-Path $env:RECAP_TESSERACT_LIB) 'bin'
$Ffmpeg = (Get-Command ffmpeg.exe).Source
$Ffprobe = (Get-Command ffprobe.exe).Source
$Iscc = (Get-Command ISCC.exe).Source

# The C++ build tools: dumpbin, and the C++ runtime that Qt and Tesseract need, put beside the
# program so that nothing has to be installed for all users.
$msvc = Find-Msvc
if (-not $msvc) { throw 'The C++ build tools are missing (see setup.ps1)' }
$build = Join-Path $msvc 'VC\Auxiliary\Build'
$tools = (Get-Content (Join-Path $build 'Microsoft.VCToolsVersion.default.txt')).Trim()
$redist = (Get-Content (Join-Path $build 'Microsoft.VCRedistVersion.default.txt')).Trim()
$Dumpbin = Join-Path $msvc "VC\Tools\MSVC\$tools\bin\Hostx64\x64\dumpbin.exe"
$Runtime = (Get-Item (Join-Path $msvc "VC\Redist\MSVC\$redist\x64\Microsoft.VC*.CRT")).FullName

# The workspace version, from Cargo.toml.
$Version = (Select-String -Path (Join-Path $Root 'Cargo.toml') -Pattern '^version = "(.+)"$' |
    Select-Object -First 1).Matches[0].Groups[1].Value

if (-not $NoBuild) {
    & cargo build --release -p recap --manifest-path (Join-Path $Root 'Cargo.toml')
    Assert-Ran 'cargo build'
}
$Exe = Join-Path $Root 'target\release\recap.exe'

Write-Host "Gathering Recap $Version in $Stage"
if (Test-Path $Stage) { Remove-Item -Recurse -Force $Stage }
Copy-Into $Stage $Exe
Set-Content -Encoding ascii (Join-Path $Stage 'installed.txt') @(
    'Left by the Recap installer. Recap only adds itself to the programs that start at login',
    'when this file is beside recap.exe.')

# Qt. The C++ runtime is added below, and the translations not at all: Recap is in English.
# Left out: opengl32sw.dll, Mesa's software OpenGL, which Qt Quick has no use for on Direct3D;
# the QML debugger; touch input from TUIO; and the network plugins, as Recap uses none.
& (Join-Path $QtBin 'windeployqt.exe') --release --verbose 0 --no-translations `
    --no-compiler-runtime --no-opengl-sw `
    --skip-plugin-types qmltooling,generic,networkinformation,tls `
    --qmldir (Join-Path $Root 'crates\recap-app\qml') $Stage\recap.exe
Assert-Ran 'windeployqt'

Copy-Into $Stage $Ffmpeg, $Ffprobe
Copy-Into (Join-Path $Stage 'tessdata') (Join-Path $env:TESSDATA_PREFIX 'eng.traineddata')
$fonts = Get-ChildItem -Recurse -File $env:RECAP_FONTS -Include *.ttf, *.otf
Copy-Into (Join-Path $Stage 'fonts') $fonts.FullName

# Every DLL that something here loads and that comes from Tesseract's build, Qt or the C++
# runtime, and what those load in turn. The rest are Windows' own.
$from = @($TesseractBin, $Runtime, $QtBin)
$queue = [Collections.Generic.Queue[string]]::new(
    [string[]](Get-ChildItem -Recurse -File $Stage -Include *.exe, *.dll).FullName)
$known = @{}
while ($queue.Count) {
    $file = $queue.Dequeue()
    $imports = & $Dumpbin /nologo /dependents $file |
        Where-Object { $_ -match '^\s+(\S+\.dll)\s*$' } | ForEach-Object { $Matches[1] }
    Assert-Ran "dumpbin $file"
    foreach ($dll in $imports) {
        if ($known[$dll] -or (Test-Path (Join-Path $Stage $dll))) { continue }
        $known[$dll] = $true
        $source = $from | ForEach-Object { Join-Path $_ $dll } | Where-Object { Test-Path $_ } |
            Select-Object -First 1
        if ($source) {
            Copy-Into $Stage $source
            $queue.Enqueue((Join-Path $Stage $dll))
        }
    }
}

# ----- Licences ---------------------------------------------------------------------------

$Licenses = Join-Path $Stage 'licenses'
New-Folder $Licenses
Copy-Item (Join-Path $Root 'LICENSE') (Join-Path $Licenses 'Recap.txt')
Copy-Item (Join-Path $PSScriptRoot 'licenses\LGPL-3.0.txt') $Licenses
# FFmpeg's own copy of the GPL, version 3, which also completes the LGPL.
Copy-Item (Join-Path (Split-Path (Split-Path $Ffmpeg)) 'LICENSE.txt') (Join-Path $Licenses 'GPL-3.0.txt')
Copy-Item (Join-Path $env:RECAP_FONTS 'inter\LICENSE.txt') (Join-Path $Licenses 'Inter.txt')
Copy-Item (Join-Path $env:RECAP_FONTS 'jetbrains-mono\OFL.txt') (Join-Path $Licenses 'JetBrains Mono.txt')

# Each vcpkg port that put a DLL here: its copyright file, from the list of files it installed.
$vcpkg = Split-Path $TesseractBin
$info = Join-Path (Split-Path $vcpkg) 'vcpkg\info'
$triplet = Split-Path -Leaf $vcpkg
$ports = [ordered]@{}
foreach ($list in Get-ChildItem $info -Filter '*.list') {
    # <port>_<version>_<triplet>.list
    if ($list.BaseName -notmatch '^(.+?)_([^_]+)_[^_]+$') { continue }
    $port, $portVersion = $Matches[1], $Matches[2]
    foreach ($line in Get-Content $list.FullName) {
        if ($line -match "^$([regex]::Escape($triplet))/bin/([^/]+\.dll)$" -and
            (Test-Path (Join-Path $Stage $Matches[1]))) {
            $ports[$port] = $portVersion
            break
        }
    }
}
foreach ($port in $ports.Keys) {
    Copy-Item (Join-Path $vcpkg "share\$port\copyright") (Join-Path $Licenses "$port.txt")
}

$ffmpegBuild = Split-Path -Leaf (Split-Path (Split-Path $Ffmpeg))
$qtVersion = (& $env:QMAKE -query QT_VERSION).Trim()
$portList = ($ports.Keys | ForEach-Object { "    $_ $($ports[$_])" }) -join "`r`n"
Set-Content -Encoding ascii (Join-Path $Licenses 'README.txt') @"
Recap $Version is free software under the MIT licence (Recap.txt). It comes with the
following, each under its own licence.

Qt $qtVersion, under the GNU LGPL version 3 (LGPL-3.0.txt, which builds on GPL-3.0.txt).
The Qt DLLs beside recap.exe can be replaced with your own build of the same version.
Source: https://download.qt.io/official_releases/qt/
Qt Multimedia plays video with FFmpeg's libraries (avcodec, avformat, avutil, swresample
and swscale DLLs), built by Qt under the GNU LGPL version 2.1 or later, here version 3.
Source: https://ffmpeg.org, the version Qt $qtVersion names in its documentation.
Qt includes third-party code, listed at https://doc.qt.io/qt-6/licenses-used-in-qt.html

FFmpeg (ffmpeg.exe and ffprobe.exe), under the GNU GPL version 3 (GPL-3.0.txt).
This is the build $ffmpegBuild from
https://github.com/BtbN/FFmpeg-Builds, which also has the scripts that made it; its
version names the FFmpeg commit, whose source is at https://github.com/FFmpeg/FFmpeg.
For three years from this release, the complete corresponding source of these two
programs is also available on request: open an issue at
https://github.com/Oppossome/recap-qt/issues.

Tesseract and the libraries it uses, built with vcpkg (one file each, by name):
$portList

The English text data for Tesseract (tessdata\eng.traineddata), version 4.1.0, under
the Apache License 2.0 (tesseract.txt).

Inter (Inter.txt) and JetBrains Mono (JetBrains Mono.txt), under the SIL Open Font
License 1.1.

The Microsoft Visual C++ runtime DLLs, redistributed under the Visual Studio licence.
"@

# ----- Installer --------------------------------------------------------------------------

$name = "recap-$Version-x86_64-setup"
# One installer in $Out, so recap-*-setup.exe names it: an older version's can linger in a cached target.
Get-ChildItem -Path $Out -Filter 'recap-*-setup.exe' -ErrorAction SilentlyContinue | Remove-Item -Force
Write-Host 'Building the installer'
& $Iscc --quiet "--define=Version=$Version" "--define=Stage=$Stage" "--output-dir=$Out" `
    "--output-filename=$name" (Join-Path $PSScriptRoot 'recap.iss')
Assert-Ran 'Inno Setup'
Write-Host "Made $(Join-Path $Out "$name.exe")"
