& {
    $ErrorActionPreference = 'Stop'
    $architecture = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
    $arch = switch ($architecture.ToString()) {
        'X64' { 'amd64' }
        'Arm64' { 'arm64' }
        default { throw "Unsupported architecture: $architecture" }
    }
    $hashes = @{
        # RELEASE_DIGESTS
    }
    $asset = "cx-windows-$arch.exe"
    $dest = if ($env:CX_BIN_DIR) { $env:CX_BIN_DIR } else { Join-Path $HOME '.local\bin' }
    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $tmp = Join-Path $dest ([IO.Path]::GetRandomFileName())
    try {
        curl.exe --proto '=https' --proto-redir '=https' -fsSL -o $tmp "RELEASE_URL/$asset"
        if ($LASTEXITCODE -ne 0) { throw 'Download failed' }
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $tmp).Hash -ne $hashes[$asset]) {
            throw 'Checksum mismatch'
        }
        Move-Item -Force -LiteralPath $tmp -Destination (Join-Path $dest 'cx.exe')
        Write-Output "Installed $dest\cx.exe"
    } finally {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp }
    }
}
