# Specwave launcher for the Claude Code plugin, PowerShell edition (ARCHITECTURE §10).
#
# Same behaviour as bin/specwave: run the specwave binary whose version matches
# .claude-plugin/plugin.json, from PATH (fully qualified entries only, this
# launcher's own directory skipped, about 1 s for a candidate to report its
# version), from the cache (re-verified on every run), or downloaded from the
# release (HTTPS only unless SPECWAVE_RELEASE_BASE_URL is set, at most
# 100 MiB), verified against the SHA-256 pinned in bin/checksums.txt, cached
# with an atomic rename, then run with the given arguments.
#
# Fail open (FR-06, NFR-05): whenever no verified binary can be provided it
# prints exactly one line on stderr, nothing on stdout, and exits 0. A binary
# that does not match its pinned checksum is deleted and never executed.
#
# For the "hook" subcommand it skips the download, writes nothing on stderr
# unless SPECWAVE_DEBUG=1, and exits 0 even when the binary cannot start.
#
# Works on Windows PowerShell 5.1 and PowerShell 7 on any OS.
#
# Environment: SPECWAVE_RELEASE_BASE_URL, SPECWAVE_DEBUG and
# SPECWAVE_LAUNCHER_PROBE, as in bin/specwave.

$Name = 'specwave'
$DefaultBase = 'https://github.com/santekno/specwave/releases/download'
$MaxDownloadBytes = 104857600

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# "hook" is the forwarder that SessionStart and SessionEnd run (ADR-028):
# it never downloads and stays silent unless SPECWAVE_DEBUG=1.
$HookMode = ($args.Count -gt 0 -and $args[0] -eq 'hook')
$Quiet = $HookMode -and ($env:SPECWAVE_DEBUG -ne '1')
if ($Quiet) {
    # PowerShell's own error output only; a child keeps its OS stderr handle.
    try { [Console]::SetError([IO.TextWriter]::Null) } catch { }
}

function Stop-Launcher([string]$Message) {
    if (-not $Quiet) {
        $line = ($Message -replace '[\r\n]+', ' ').Trim()
        [Console]::Error.WriteLine("${Name}: $line")
    }
    exit 0
}

if ($env:SPECWAVE_LAUNCHER_PROBE) { exit 0 }

$onWindows = $true
if ($PSVersionTable.PSVersion.Major -ge 6) { $onWindows = [bool]$IsWindows }

# Test-FullPath: a fully qualified path, never one relative to the working
# directory (which is the project, where a file could be planted).
function Test-FullPath([string]$Path) {
    if (-not $Path) { return $false }
    if ($onWindows) { return ($Path -match '^[A-Za-z]:[\\/]' -or $Path -match '^\\\\') }
    return $Path.StartsWith('/')
}

# Test-Version PATH WANT TIMEOUTMS: true when PATH prints "<name> <want> ..."
# and exits 0 within TIMEOUTMS; a slower candidate is killed.
function Test-Version([string]$Path, [string]$Want, [int]$TimeoutMs) {
    $p = $null
    try {
        $psi = New-Object System.Diagnostics.ProcessStartInfo
        $psi.FileName = $Path
        $psi.Arguments = 'version'
        $psi.UseShellExecute = $false
        $psi.CreateNoWindow = $true
        $psi.RedirectStandardInput = $true
        $psi.RedirectStandardOutput = $true
        $psi.RedirectStandardError = $true
        $psi.EnvironmentVariables['SPECWAVE_LAUNCHER_PROBE'] = '1'
        $p = [System.Diagnostics.Process]::Start($psi)
        $p.StandardInput.Close()
        $outTask = $p.StandardOutput.ReadToEndAsync()
        $null = $p.StandardError.ReadToEndAsync()
        if (-not $p.WaitForExit($TimeoutMs)) {
            try { $p.Kill() } catch { }
            return $false
        }
        if ($p.ExitCode -ne 0) { return $false }
        # A child of the candidate may still hold its stdout open.
        if (-not $outTask.Wait(500)) { return $false }
        $first = ("$($outTask.Result)" -split "`n")[0].Trim()
        $fields = $first -split '\s+'
        return ($fields.Count -ge 2 -and $fields[0] -eq $Name -and $fields[1].TrimStart('v') -eq $Want)
    } catch {
        return $false
    } finally {
        if ($p) { $p.Dispose() }
    }
}

function Get-Sha256([string]$Path) {
    return (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
}

# Test-PrivateDir DIR: DIR is a real directory, not a symlink or junction; off
# Windows it must also belong to this user with no group or other write.
function Test-PrivateDir([string]$Dir) {
    try {
        $item = Get-Item -LiteralPath $Dir -Force
    } catch {
        return $false
    }
    if (-not $item.PSIsContainer) { return $false }
    if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { return $false }
    if ($onWindows) { return $true }
    $fields = ("$(& ls -ldn -- $Dir 2>$null)".Trim()) -split '\s+'
    $uid = "$(& id -u 2>$null)".Trim()
    if ($fields.Count -lt 3 -or -not $uid -or $fields[2] -ne $uid) { return $false }
    $mode = $fields[0]
    if ($mode.Length -lt 10 -or $mode[0] -ne 'd' -or $mode[5] -eq 'w' -or $mode[8] -eq 'w') { return $false }
    return $true
}

$bin = $null
try {
    # --- locate the plugin ---------------------------------------------------
    $selfDir = (Resolve-Path -LiteralPath (Split-Path -Parent $PSCommandPath)).ProviderPath
    $root = Split-Path -Parent $selfDir
    $manifest = Join-Path (Join-Path $root '.claude-plugin') 'plugin.json'
    try {
        $version = [string](Get-Content -Raw -LiteralPath $manifest | ConvertFrom-Json).version
    } catch {
        Stop-Launcher "cannot read $manifest"
    }
    if ($version -notmatch '^[0-9A-Za-z.+-]+$') { Stop-Launcher "no usable `"version`" in $manifest" }

    # --- platform ------------------------------------------------------------
    if ($onWindows) { $os = 'windows'; $ext = '.exe' }
    elseif ($IsMacOS) { $os = 'darwin'; $ext = '' }
    elseif ($IsLinux) { $os = 'linux'; $ext = '' }
    else { Stop-Launcher 'unsupported operating system' }

    $archName = $null
    try { $archName = [string][System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture } catch { }
    if (-not $archName) {
        $archName = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    }
    switch -Regex ($archName) {
        '^(X64|AMD64|x86_64)$' { $arch = 'amd64'; break }
        # Windows on Arm runs the amd64 build under emulation; FR-03 ships no windows/arm64.
        '^(Arm64|ARM64|aarch64)$' { $arch = if ($os -eq 'windows') { 'amd64' } else { 'arm64' }; break }
        default { Stop-Launcher "unsupported CPU architecture: $archName" }
    }
    $asset = "${Name}_${version}_${os}_${arch}${ext}"
    $exeName = "$Name$ext"

    # --- 1. a matching binary on PATH ----------------------------------------
    foreach ($dir in ($env:PATH -split [IO.Path]::PathSeparator)) {
        if (-not (Test-FullPath $dir)) { continue }
        $candidate = Join-Path $dir $exeName
        if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) { continue }
        try { $realDir = (Resolve-Path -LiteralPath $dir).ProviderPath } catch { continue }
        if ($realDir.TrimEnd('\', '/') -eq $selfDir.TrimEnd('\', '/')) { continue }
        if (Test-Version $candidate $version 1000) { $bin = $candidate; break }
    }

    if (-not $bin) {
        # --- 2. the verified cache -------------------------------------------
        $sumsFile = Join-Path $selfDir 'checksums.txt'
        if (-not (Test-Path -LiteralPath $sumsFile -PathType Leaf)) { Stop-Launcher "cannot read pinned checksums $sumsFile" }
        $pinned = $null
        foreach ($line in (Get-Content -LiteralPath $sumsFile)) {
            $f = "$line".Trim() -split '\s+'
            if ($f.Count -ne 2 -or $f[0].StartsWith('#')) { continue }
            if ($f[1] -eq $asset -or $f[1] -eq "*$asset") { $pinned = $f[0].ToLowerInvariant(); break }
        }
        if (-not $pinned) { Stop-Launcher "no pinned checksum for $asset in $sumsFile" }
        if ($pinned -notmatch '^[0-9a-f]{64}$') { Stop-Launcher "malformed pinned checksum for $asset in $sumsFile" }

        $cacheRoot = $null
        if (Test-FullPath $env:XDG_CACHE_HOME) {
            $cacheRoot = $env:XDG_CACHE_HOME
        } else {
            $homeDir = $env:HOME
            if (-not (Test-FullPath $homeDir)) { $homeDir = [Environment]::GetFolderPath('UserProfile') }
            if (-not $homeDir) { Stop-Launcher 'HOME is not set; cannot locate the cache' }
            $cacheRoot = Join-Path $homeDir '.cache'
        }
        $nameDir = Join-Path $cacheRoot $Name
        $cacheDir = Join-Path $nameDir $version
        $cached = Join-Path $cacheDir $exeName

        # An existing cache directory that is a link, belongs to someone else,
        # or is writable by others is not used at all.
        foreach ($d in @($nameDir, $cacheDir)) {
            if ((Test-Path -LiteralPath $d) -and -not (Test-PrivateDir $d)) {
                Stop-Launcher "cache directory $d is not a private directory of this user; not using it"
            }
        }

        if (Test-Path -LiteralPath $cached) {
            $item = Get-Item -LiteralPath $cached -Force
            if (-not $item.PSIsContainer -and -not ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -and (Get-Sha256 $cached) -eq $pinned) {
                $bin = $cached
            } else {
                # stale or altered copy: fetch a fresh one
                Remove-Item -LiteralPath $cached -Force -ErrorAction SilentlyContinue
            }
        }

        if (-not $bin) {
            # --- 3. download, verify, cache ----------------------------------
            if ($HookMode) { Stop-Launcher "no verified $asset cached or on PATH; hook not forwarded (hook never downloads)" }
            $overridden = [bool]$env:SPECWAVE_RELEASE_BASE_URL
            $base = if ($overridden) { $env:SPECWAVE_RELEASE_BASE_URL } else { $DefaultBase }
            $url = "$base/v$version/$asset"
            try {
                New-Item -ItemType Directory -Force -Path $cacheDir | Out-Null
                if (-not $onWindows) {
                    & chmod 700 $nameDir $cacheDir
                    if ($LASTEXITCODE -ne 0) { throw 'chmod failed' }
                }
            } catch {
                Stop-Launcher "cannot create cache directory $cacheDir"
            }
            foreach ($d in @($nameDir, $cacheDir)) {
                if (-not (Test-PrivateDir $d)) { Stop-Launcher "cache directory $d is not a private directory of this user; not using it" }
            }
            # Keep the extension: Windows runs only .exe files as programs.
            $tmp = Join-Path $cacheDir (".$Name.download." + [Guid]::NewGuid().ToString('N') + $ext)
            try {
                try {
                    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
                } catch { }
                try {
                    $resp = Invoke-WebRequest -Uri $url -OutFile $tmp -PassThru -UseBasicParsing -TimeoutSec 300 -MaximumRedirection 10
                } catch {
                    Stop-Launcher "cannot download $url"
                }
                # The final address after redirects: ResponseUri on Windows
                # PowerShell 5.1, RequestMessage.RequestUri on PowerShell 7.
                $finalUri = $null
                try { $finalUri = $resp.BaseResponse.ResponseUri } catch { }
                if (-not $finalUri) { try { $finalUri = $resp.BaseResponse.RequestMessage.RequestUri } catch { } }
                if (-not $overridden -and (-not $finalUri -or $finalUri.Scheme -ne 'https')) {
                    Stop-Launcher "download of $asset did not end on an HTTPS address; refusing it"
                }
                if ((Get-Item -LiteralPath $tmp).Length -gt $MaxDownloadBytes) {
                    Stop-Launcher "downloaded $asset is larger than $MaxDownloadBytes bytes; refusing it"
                }
                $got = Get-Sha256 $tmp
                if ($got -ne $pinned) {
                    Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue
                    Stop-Launcher "checksum mismatch for ${asset}: got $got, pinned $pinned; deleted it and will not run it"
                }
                if (-not $onWindows) {
                    & chmod 755 $tmp
                    if ($LASTEXITCODE -ne 0) { Stop-Launcher "cannot make $tmp executable" }
                }
                # A first run may wait for an OS security scan, so the new binary gets 10 s.
                if (-not (Test-Version $tmp $version 10000)) { Stop-Launcher "downloaded $asset verified but does not run here or is not version $version" }
                try {
                    Move-Item -LiteralPath $tmp -Destination $cached -Force
                } catch {
                    Stop-Launcher "cannot move the verified binary into $cacheDir"
                }
                $bin = $cached
            } finally {
                if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue }
            }
        }
    }
} catch {
    Stop-Launcher "unexpected error: $($_.Exception.Message)"
}

Remove-Item Env:SPECWAVE_LAUNCHER_PROBE -ErrorAction SilentlyContinue
if ($HookMode) {
    # The forwarder always exits 0; a binary that cannot start ends the hook
    # the same way, silently unless SPECWAVE_DEBUG=1.
    try {
        & $bin @args
    } catch {
        if (-not $Quiet) { [Console]::Error.WriteLine("${Name}: cannot start ${bin}: $($_.Exception.Message)") }
    }
    exit 0
}
$ErrorActionPreference = 'Continue'
& $bin @args
exit $LASTEXITCODE
