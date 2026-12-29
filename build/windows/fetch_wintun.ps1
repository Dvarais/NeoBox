param(
    [string]$TargetPath = (Join-Path (Resolve-Path (Join-Path $PSScriptRoot "..\..")) "wintun.dll")
)

$ErrorActionPreference = "Stop"

$ExpectedSha256 = "F7BA89005544BE9D85231A9E0D5F23B2D15B3311667E2DAD0DEBD344918A3F80"
$WintunZipUrl = "https://www.wintun.net/builds/wintun-0.14.1.zip"

if (Test-Path -LiteralPath $TargetPath) {
    $actual = (Get-FileHash -LiteralPath $TargetPath -Algorithm SHA256).Hash
    if ($actual -eq $ExpectedSha256) {
        Write-Host "wintun.dll verified (SHA-256: $actual)."
        exit 0
    }
    Write-Warning "Existing wintun.dll SHA-256 mismatch (got $actual, expected $ExpectedSha256). Re-downloading..."
}

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("neobox-wintun-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

try {
    $zipPath = Join-Path $tmpDir "wintun.zip"
    $extractDir = Join-Path $tmpDir "extract"

    Write-Host "Downloading Wintun 0.14.1 from $WintunZipUrl..."
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    Invoke-WebRequest -Uri $WintunZipUrl -OutFile $zipPath -UseBasicParsing

    Expand-Archive -LiteralPath $zipPath -DestinationPath $extractDir -Force
    $dllSource = Join-Path $extractDir "wintun\bin\amd64\wintun.dll"
    if (-not (Test-Path -LiteralPath $dllSource)) {
        throw "wintun\bin\amd64\wintun.dll not found inside archive"
    }

    $actual = (Get-FileHash -LiteralPath $dllSource -Algorithm SHA256).Hash
    if ($actual -ne $ExpectedSha256) {
        throw "Downloaded wintun.dll SHA-256 mismatch: got $actual, expected $ExpectedSha256"
    }

    $parent = Split-Path -Parent $TargetPath
    if (-not (Test-Path -LiteralPath $parent)) {
        New-Item -ItemType Directory -Path $parent -Force | Out-Null
    }
    Copy-Item -LiteralPath $dllSource -Destination $TargetPath -Force
    Write-Host "wintun.dll installed and verified (SHA-256: $actual)."
}
finally {
    if (Test-Path -LiteralPath $tmpDir) {
        Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
