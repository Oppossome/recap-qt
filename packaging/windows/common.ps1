# Shared by setup.ps1, package.ps1 and smoke-test.ps1, which dot-source it.

# What setup.ps1 sets for a dev build, besides PATH (also on GitHub Actions).
$DevVariables = @('QMAKE', 'RECAP_FONTS', 'RECAP_TESSERACT_LIB', 'TESSDATA_PREFIX')

function Assert-Ran([string]$What) {
    if ($LASTEXITCODE -ne 0) { throw "$What failed (exit code $LASTEXITCODE)" }
}

function New-Folder([string]$Path) {
    New-Item -ItemType Directory -Force $Path | Out-Null
}

# The Visual Studio installation with the C++ build tools, or nothing.
function Find-Msvc {
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
    if (Test-Path $vswhere) {
        & $vswhere -latest -products * -property installationPath `
            -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64
    }
}
