$ErrorActionPreference = 'Stop'

$Repo = 'Syntheticlight/CFmcp'
$InstallDir = if ($env:CFMCP_INSTALL_DIR) { $env:CFMCP_INSTALL_DIR } else { Join-Path $env:USERPROFILE '.local\bin' }
$Asset = 'CFmcp-windows-amd64.exe'
$BaseUrl = "https://github.com/$Repo/releases/latest/download"

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("cfmcp-install-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

try {
    $BinTmp = Join-Path $TmpDir $Asset
    $SumTmp = Join-Path $TmpDir 'SHA256SUMS'
    Write-Host "==> Downloading $Asset from $Repo..."
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $BinTmp -UseBasicParsing
    Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $SumTmp -UseBasicParsing

    $ExpectedLine = Get-Content -LiteralPath $SumTmp | Where-Object { $_ -match ([regex]::Escape($Asset) + '$') } | Select-Object -First 1
    if (-not $ExpectedLine) { throw "Checksum entry not found for $Asset" }
    $Expected = ($ExpectedLine.Trim() -split '\s+')[0].ToLowerInvariant()
    $Actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $BinTmp).Hash.ToLowerInvariant()
    if ($Expected -ne $Actual) { throw "SHA-256 mismatch! expected=$Expected actual=$Actual" }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Target = Join-Path $InstallDir 'CFmcp.exe'
    Move-Item -LiteralPath $BinTmp -Destination $Target -Force

    $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not $UserPath) { $UserPath = '' }
    if (($UserPath -split ';') -notcontains $InstallDir) {
        [Environment]::SetEnvironmentVariable('Path', ($InstallDir + ';' + $UserPath).TrimEnd(';'), 'User')
        Write-Host "==> Added $InstallDir to User PATH"
    }
    if (($env:Path -split ';') -notcontains $InstallDir) {
        $env:Path = ($InstallDir + ';' + $env:Path).TrimEnd(';')
    }

    Write-Host "==> Installed CFmcp to $Target (SHA-256 verified)"
    & $Target version
    Write-Host ""
    Write-Host "Quick start:"
    Write-Host "  CFmcp init"
    Write-Host "  CFmcp --quick-tunnel"
} finally {
    Remove-Item -LiteralPath $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
