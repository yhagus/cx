& {
    $ErrorActionPreference = 'Stop'
    $architecture = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
    $targets = @{
        # RELEASE_TARGETS
    }
    $target = $targets[$architecture.ToString()]
    if (-not $target) { throw "Unsupported architecture or unbuilt installer. Use the installer from GitHub Releases." }
    $dest = if ($env:CX_BIN_DIR) { $env:CX_BIN_DIR } else { Join-Path $HOME '.local\bin' }
    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $tmp = Join-Path $dest ([IO.Path]::GetRandomFileName())
    try {
        curl.exe --proto '=https' --proto-redir '=https' -fsSL -o $tmp "RELEASE_URL/$($target.File)"
        if ($LASTEXITCODE -ne 0) { throw 'Download failed' }
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $tmp).Hash -ne $target.SHA256) {
            throw 'Checksum mismatch'
        }
        Move-Item -Force -LiteralPath $tmp -Destination (Join-Path $dest 'cx.exe')
        Write-Output "Installed $dest\cx.exe"
    } finally {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp }
    }
}
