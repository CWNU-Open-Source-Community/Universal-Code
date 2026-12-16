#Requires -Version 7.0
<#
.SYNOPSIS
Package a verified, self-contained Windows x64 build as a local per-user trial.
.EXAMPLE
.\New-TrialWizard.ps1 -Repository D:\path\to\Universal-Code
.EXAMPLE
.\New-TrialWizard.ps1 -Repository D:\path\to\Universal-Code -UseExistingBuild
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string]$Repository,
    [string]$ToolRoot = (Join-Path $env:LOCALAPPDATA 'Universal-Code\Trials\Installer'),
    [switch]$UseExistingBuild
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Windows is required.' }
$root = (Get-Item -LiteralPath $Repository).FullName
$payload = Join-Path $root 'build\desktop'
$dist = Join-Path $root 'build\trial-wizard'
$kit = (Get-Item -LiteralPath $ToolRoot).FullName
$compiler = Join-Path $kit 'InnoSetup-6.7.3\ISCC.exe'
$messages = Join-Path $kit 'ChineseSimplified.isl'
$wizard = Join-Path $root 'packaging\windows\trial'
$source = Join-Path $wizard 'Universal-Code.Wizard.iss'
if ((Get-FileHash -LiteralPath $messages).Hash -ne 'E0B0B350E2245F3C5E65586DFE43D574F6E7F06F2261149ABA284954B3FC9A8D') {
    throw 'Unexpected Simplified Chinese language file.'
}
$icon = Join-Path $root 'packaging\windows\Universal-Code.ico'
if ((Get-FileHash -LiteralPath $compiler).Hash -ne '0A8757031B33777E4C9CBFFEE40F11A5062B36D25CBE144C1DB73B6102B80AD7') {
    throw 'Unexpected Inno Setup compiler.'
}
$revision = git -C $root rev-parse HEAD
if ($LASTEXITCODE -or $revision -cnotmatch '^[0-9a-f]{40}$') { throw 'No source revision.' }
$epoch = git -C $root show -s --format=%ct HEAD
if ($LASTEXITCODE -or $epoch -notmatch '^[0-9]+$') { throw 'No source timestamp.' }
$time = [DateTimeOffset]::FromUnixTimeSeconds([long]$epoch).ToOffset([TimeSpan]::FromHours(8))
$short = $revision.Substring(0,8)
$semver = (Get-Content -Raw -Encoding utf8 -LiteralPath (Join-Path $root 'web\package.json') | ConvertFrom-Json).version
$version = 'v{0}-trial.{1}.{2}' -f $semver, $time.ToString('yyyyMMdd'), $short
$numeric = '{0}.{1}.{2}.{3}' -f $time.Year, $time.Month, $time.Day, ($time.Hour * 60 + $time.Minute)
if (-not $UseExistingBuild) {
    & (Join-Path $root 'scripts\build-desktop.ps1') -Version $version -VerifyReproducible
    if ($LASTEXITCODE) { throw 'Desktop build failed.' }
}
$meta = Get-Content -LiteralPath (Join-Path $payload 'release-metadata.json') -Raw -Encoding utf8 | ConvertFrom-Json
$compat = Get-Content -LiteralPath (Join-Path $payload 'windows-compatibility.json') -Raw -Encoding utf8 | ConvertFrom-Json
if ($meta.revision -cne $revision -or $meta.modified -or $meta.app_version -cne $version -or
    $meta.source_date_epoch -ne [long]$epoch -or $meta.target_os -ne 'windows' -or $meta.target_arch -ne 'amd64' -or
    -not $meta.reproducible -or -not $meta.reproducibility_checked -or -not $compat.automated_checks_passed -or
    $meta.sha256 -ne $compat.sha256 -or $meta.sha256 -ne (Get-FileHash -LiteralPath (Join-Path $payload 'Universal-Code.exe')).Hash -or
    $meta.local_test_guide_sha256 -ne (Get-FileHash -LiteralPath (Join-Path $payload 'LOCAL-TEST-GUIDE.txt')).Hash) {
    throw 'A clean, reproducible desktop build for the selected revision is required.'
}

# Only the four explicitly named files in the .iss are installed. No profiles or runtime data.
$null = New-Item -ItemType Directory -Path $dist -Force
$headerIcon = Join-Path $root 'packaging\windows\Assets\Square150x150Logo.png'
$helperSrc = Join-Path $dist 'preferences.go'
$helper = Join-Path $dist 'TrialPreferences.exe'
$changes = git -C $root status --porcelain --untracked-files=normal
if ($LASTEXITCODE -or $changes) { throw 'Build the preferences helper from the same clean source as the desktop client.' }
Copy-Item -LiteralPath (Join-Path $wizard 'preferences.go') -Destination $helperSrc
Push-Location -LiteralPath $root
try {
    if ((go env CGO_ENABLED) -ne '1' -or (go env GOARCH) -ne 'amd64' -or (go env GOVERSION) -ne $meta.go_version) {
        throw 'Use the Windows x64 desktop Go toolchain with CGO enabled.'
    }
    go build -mod=readonly -trimpath -ldflags '-s -w -H=windowsgui' -o $helper $helperSrc
    if ($LASTEXITCODE) { throw 'Preferences helper build failed.' }
} finally {
    Pop-Location
}
$name = 'Universal-Code-Setup-Wizard-' + $time.ToString('yyyyMMdd') + '-' + $short
$compilerArgs = @('/Q', "/O$dist", "/F$name", "/DPayload=$payload", "/DArtwork=$icon",
    "/DHelper=$helper", "/DLanguageFile=$messages", "/DHeaderIcon=$headerIcon", "/DBuildLabel=$($time.ToString('yyyy.MM.dd'))  /  $short",
    "/DTrialVersion=$version", "/DNumericVersion=$numeric", "/DSourceEpoch=$epoch", $source)
& $compiler @compilerArgs
if ($LASTEXITCODE) { throw "ISCC failed with exit code $LASTEXITCODE." }
$package = Join-Path $dist ($name + '.exe')
Get-FileHash -LiteralPath $package -Algorithm SHA256 | Select-Object Path, Hash
