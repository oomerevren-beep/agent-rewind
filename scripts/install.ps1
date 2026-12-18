# agent-rewind installer for Windows.
# Downloads the release binary, verifies its SHA-256 sidecar (and its
# Sigstore attestation when `gh` is available), and installs it to
# %LOCALAPPDATA%\Programs\agent-rewind (override with
# $env:AGENT_REWIND_INSTALL_DIR), adding that directory to your user PATH.
#
# Pin a version:  $env:AGENT_REWIND_VERSION = "0.2.0"; .\install.ps1
# (a leading "v" is optional)
$ErrorActionPreference = "Stop"

$Repo = "oomerevren-beep/agent-rewind"
$Version = if ($env:AGENT_REWIND_VERSION) { $env:AGENT_REWIND_VERSION } else { "latest" }
$InstallDir = if ($env:AGENT_REWIND_INSTALL_DIR) { $env:AGENT_REWIND_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\agent-rewind" }

$Arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    "AMD64" { "amd64" }
    "ARM64" { "amd64" } # no native arm64 Windows asset yet; amd64 runs under emulation
    default { throw "install: unsupported architecture '$env:PROCESSOR_ARCHITECTURE'" }
}
$Asset = "agent-rewind-windows-$Arch.exe"
if ($Version -eq "latest") {
    $Base = "https://github.com/$Repo/releases/latest/download"
} elseif ($Version.StartsWith("v")) {
    $Base = "https://github.com/$Repo/releases/download/$Version"
} else {
    $Base = "https://github.com/$Repo/releases/download/v$Version"
}

$Tmp = Join-Path $env:TEMP ("agent-rewind-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force $Tmp | Out-Null
try {
    Write-Host "install: downloading $Asset ($Version) ..."
    Invoke-WebRequest -UseBasicParsing -OutFile (Join-Path $Tmp "agent-rewind.exe") "$Base/$Asset"
    Invoke-WebRequest -UseBasicParsing -OutFile (Join-Path $Tmp "agent-rewind.exe.sha256") "$Base/$Asset.sha256"

    $Expected = ((Get-Content (Join-Path $Tmp "agent-rewind.exe.sha256") -Raw).Trim() -split '\s+')[0].ToLower()
    $Actual = (Get-FileHash (Join-Path $Tmp "agent-rewind.exe") -Algorithm SHA256).Hash.ToLower()
    if ($Expected -ne $Actual) {
        throw "install: CHECKSUM MISMATCH (expected $Expected, got $Actual) -- aborting"
    }
    Write-Host "install: checksum OK"

    if (Get-Command gh -ErrorAction SilentlyContinue) {
        # PS 5.1 turns native stderr into a terminating error under Stop; relax around gh.
        $PrevEAP = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        gh attestation verify (Join-Path $Tmp "agent-rewind.exe") --repo $Repo 2>$null | Out-Null
        $AttestExit = $LASTEXITCODE
        $ErrorActionPreference = $PrevEAP
        if ($AttestExit -eq 0) {
            Write-Host "install: Sigstore attestation verified"
        } else {
            Write-Warning "attestation verification unavailable/failed (older releases have none); continuing with checksum-verified binary"
        }
    }

    New-Item -ItemType Directory -Force $InstallDir | Out-Null
    Copy-Item (Join-Path $Tmp "agent-rewind.exe") (Join-Path $InstallDir "agent-rewind.exe") -Force
    Write-Host "install: installed $(Join-Path $InstallDir 'agent-rewind.exe')"

    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (($UserPath -split ';') -notcontains $InstallDir) {
        [Environment]::SetEnvironmentVariable("Path", "$UserPath;$InstallDir", "User")
        Write-Host "install: added $InstallDir to your user PATH (restart your terminal to pick it up)"
    }

    & (Join-Path $InstallDir "agent-rewind.exe") version
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
