$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Version = if ([string]::IsNullOrWhiteSpace($env:AGY_STATUSLINE_VERSION)) { 'latest' } else { $env:AGY_STATUSLINE_VERSION.Trim() }
$InstallDir = if ([string]::IsNullOrWhiteSpace($env:AGY_STATUSLINE_INSTALL_DIR)) { Join-Path $env:USERPROFILE '.local\bin' } else { $env:AGY_STATUSLINE_INSTALL_DIR.Trim() }
$Repo = if ([string]::IsNullOrWhiteSpace($env:AGY_STATUSLINE_REPO)) { 'origincoder-org/agy-statusline' } else { $env:AGY_STATUSLINE_REPO.Trim() }

$rawArch = $env:PROCESSOR_ARCHITEW6432
if ([string]::IsNullOrWhiteSpace($rawArch)) {
    $rawArch = $env:PROCESSOR_ARCHITECTURE
}
if ([string]::IsNullOrWhiteSpace($rawArch)) {
    try {
        $rawArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    } catch {
        $rawArch = ''
    }
}

switch ($rawArch.ToUpperInvariant()) {
    'ARM64' { $Arch = 'arm64' }
    'AMD64' { $Arch = 'amd64' }
    'X64'   { $Arch = 'amd64' }
    default { throw "Unsupported Windows architecture: $rawArch (supported: amd64, arm64)" }
}

$Asset = "agy-statusline_windows_${Arch}.zip"
if ($Version -eq 'latest') {
    $BaseUrl = "https://github.com/$Repo/releases/latest/download"
} else {
    $BaseUrl = "https://github.com/$Repo/releases/download/$Version"
}

$ArchiveUrl = "$BaseUrl/$Asset"
$ChecksumsUrl = "$BaseUrl/checksums.txt"

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("agy-statusline-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    $ArchivePath = Join-Path $TmpDir $Asset
    $ChecksumsPath = Join-Path $TmpDir 'checksums.txt'

    Write-Host "Downloading $Asset (windows/$Arch, $Version)..."
    Invoke-WebRequest -Uri $ArchiveUrl -OutFile $ArchivePath -UseBasicParsing
    Invoke-WebRequest -Uri $ChecksumsUrl -OutFile $ChecksumsPath -UseBasicParsing

    $expectedHash = $null
    foreach ($line in (Get-Content -Path $ChecksumsPath)) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $Asset) {
                $expectedHash = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $expectedHash) {
        throw "Checksum entry for $Asset not found in checksums.txt"
    }

    $actualHash = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualHash -ne $expectedHash) {
        throw "SHA256 mismatch for ${Asset}: expected $expectedHash, got $actualHash"
    }
    Write-Host 'Verified SHA256 checksum.'

    $ExtractDir = Join-Path $TmpDir 'extract'
    Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force

    $ExtractedBin = Join-Path $ExtractDir 'agy-statusline.exe'
    if (-not (Test-Path $ExtractedBin)) {
        throw "agy-statusline.exe not found inside $Asset"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $BinPath = Join-Path $InstallDir 'agy-statusline.exe'
    Copy-Item -Path $ExtractedBin -Destination $BinPath -Force
    Write-Host "Installed binary to $BinPath"

    $normTarget = $InstallDir.TrimEnd('\', '/')
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $userEntries = @()
    if (-not [string]::IsNullOrWhiteSpace($userPath)) {
        $userEntries = @($userPath -split ';' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
    }
    $inUserPath = $false
    foreach ($entry in $userEntries) {
        if ($entry.TrimEnd('\', '/').Equals($normTarget, [System.StringComparison]::OrdinalIgnoreCase)) {
            $inUserPath = $true
            break
        }
    }
    if (-not $inUserPath) {
        $newUserPath = if ($userEntries.Count -eq 0) { $InstallDir } else { ($userEntries + $InstallDir) -join ';' }
        [Environment]::SetEnvironmentVariable('Path', $newUserPath, 'User')
        Write-Host "Added $InstallDir to User PATH."
    }

    $procEntries = @()
    if (-not [string]::IsNullOrWhiteSpace($env:Path)) {
        $procEntries = @($env:Path -split ';' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
    }
    $inProcPath = $false
    foreach ($entry in $procEntries) {
        if ($entry.TrimEnd('\', '/').Equals($normTarget, [System.StringComparison]::OrdinalIgnoreCase)) {
            $inProcPath = $true
            break
        }
    }
    if (-not $inProcPath) {
        $env:Path = if ($procEntries.Count -eq 0) { $InstallDir } else { ($procEntries + $InstallDir) -join ';' }
    }

    & $BinPath install
    if ($LASTEXITCODE -ne 0) {
        throw "agy-statusline install failed with exit code $LASTEXITCODE"
    }
} finally {
    if (Test-Path $TmpDir) {
        Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
