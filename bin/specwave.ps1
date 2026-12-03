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
# that does not match its pinned checksum is deleted and never executed. The
# cached binary is mode 0700 off Windows; a copy that another user owns or
# that group or others can write is deleted, not run (ADR-069).
#
# For the "hook" subcommand it skips the download, writes nothing on stderr
# unless SPECWAVE_DEBUG=1, and exits 0 even when the binary cannot start.
#
# Works on Windows PowerShell 5.1 and PowerShell 7 on any OS. It uses .NET
# APIs rather than module cmdlets (Get-FileHash, ConvertFrom-Json,
# Invoke-WebRequest, Test-Path, ...), so it never waits for PowerShell to
# load modules, which can take many seconds on a machine with large module
# paths.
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

# Keep only fully qualified PATH entries before any program runs, so a
# chmod or ls planted in the project directory is never found.
$pathSep = [IO.Path]::PathSeparator
$keptPath = [System.Collections.Generic.List[string]]::new()
foreach ($entry in ("$env:PATH" -split [regex]::Escape([string]$pathSep))) {
    if (Test-FullPath $entry) { $keptPath.Add($entry) }
}
$env:PATH = [string]::Join([string]$pathSep, $keptPath.ToArray())

# Test-Runnable FILE: a regular file that is not a link and, off Windows,
# has its execute bit set (an unexecutable file would be opened as a
# document instead of run).
function Test-Runnable([string]$Path) {
    if (-not [IO.File]::Exists($Path)) { return $false }
    if (([IO.File]::GetAttributes($Path) -band [IO.FileAttributes]::ReparsePoint) -ne 0) { return $false }
    if ($onWindows) { return $true }
    & test -x $Path
    return ($LASTEXITCODE -eq 0)
}

# Test-Version PATH WANT TIMEOUTMS: true when PATH prints "<name> <want> ..."
# and exits 0 within TIMEOUTMS; a slower candidate is killed.
function Test-Version([string]$Path, [string]$Want, [int]$TimeoutMs) {
    $p = $null
    try {
        $psi = [System.Diagnostics.ProcessStartInfo]::new()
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
            # PowerShell 7 (.NET Core 3+) can kill the whole tree, so a child
            # the candidate started does not outlive it.
            try {
                if ($PSVersionTable.PSVersion.Major -ge 7) { $p.Kill($true) } else { $p.Kill() }
            } catch { }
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
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $fs = [IO.File]::OpenRead($Path)
    try {
        $hash = $sha.ComputeHash($fs)
    } finally {
        $fs.Dispose()
        $sha.Dispose()
    }
    return [BitConverter]::ToString($hash).Replace('-', '').ToLowerInvariant()
}

# Test-PrivateDir DIR: DIR is a real directory, not a symlink or junction; off
# Windows it must also belong to this user with no group or other write.
function Test-PrivateDir([string]$Dir) {
    if (-not [IO.Directory]::Exists($Dir)) { return $false }
    if (([IO.File]::GetAttributes($Dir) -band [IO.FileAttributes]::ReparsePoint) -ne 0) { return $false }
    if ($onWindows) { return $true }
    $fields = ("$(& ls -ldn -- $Dir 2>$null)".Trim()) -split '\s+'
    $uid = "$(& id -u 2>$null)".Trim()
    if ($fields.Count -lt 3 -or -not $uid -or $fields[2] -ne $uid) { return $false }
    $mode = $fields[0]
    if ($mode.Length -lt 10 -or $mode[0] -ne 'd' -or $mode[5] -eq 'w' -or $mode[8] -eq 'w') { return $false }
    return $true
}

# Test-PrivateFile FILE: the cached binary is a regular file, not a link; off
# Windows it must also belong to this user with no group or other write. A
# cached binary that fails this is deleted and never run (ADR-069): whoever
# could write it may have written it after any hash. Test-Runnable keeps
# vetting PATH candidates, which are trusted by their version string.
function Test-PrivateFile([string]$Path) {
    if (-not [IO.File]::Exists($Path)) { return $false }
    if (([IO.File]::GetAttributes($Path) -band [IO.FileAttributes]::ReparsePoint) -ne 0) { return $false }
    if ($onWindows) { return $true }
    $fields = ("$(& ls -ldn -- $Path 2>$null)".Trim()) -split '\s+'
    $uid = "$(& id -u 2>$null)".Trim()
    if ($fields.Count -lt 3 -or -not $uid -or $fields[2] -ne $uid) { return $false }
    $mode = $fields[0]
    if ($mode.Length -lt 10 -or $mode[0] -ne '-' -or $mode[5] -eq 'w' -or $mode[8] -eq 'w') { return $false }
    return $true
}

# Test-OwnerOnly FILE: the mode is exactly rwx------ (a trailing @ or + that
# ls adds for extended attributes or ACLs is ignored).
function Test-OwnerOnly([string]$Path) {
    $mode = (("$(& ls -ldn -- $Path 2>$null)".Trim()) -split '\s+')[0]
    return ($mode -and $mode.Length -ge 10 -and $mode.Substring(0, 10) -ceq '-rwx------')
}

function Remove-Quietly([string]$Path) {
    try { if ([IO.File]::Exists($Path)) { [IO.File]::Delete($Path) } } catch { }
}

# Save-Download URL PATH INSECUREOK: streams URL into a new file PATH (never
# an existing one). Returns $null on success or a one-line reason. Unless
# INSECUREOK, the final address after redirects must be HTTPS. More than
# $MaxDownloadBytes is refused while streaming.
function Save-Download([string]$Url, [string]$Path, [bool]$InsecureOk) {
    $resp = $null
    $in = $null
    $out = $null
    try {
        try {
            [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        } catch { }
        # One deadline for the whole download, as curl --max-time 300 has.
        $watch = [System.Diagnostics.Stopwatch]::StartNew()
        $req = [System.Net.WebRequest]::Create($Url)
        $http = $req -as [System.Net.HttpWebRequest]
        if ($http) {
            $http.AllowAutoRedirect = $true
            $http.MaximumAutomaticRedirections = 10
            $http.Timeout = 300000
            $http.ReadWriteTimeout = 300000
        }
        $resp = $req.GetResponse()
        $final = $resp.ResponseUri
        if (-not $InsecureOk -and (-not $final -or $final.Scheme -ne 'https')) {
            return "download of $Url did not end on an HTTPS address; refusing it"
        }
        if ($resp.ContentLength -gt $MaxDownloadBytes) {
            return "download of $Url is larger than $MaxDownloadBytes bytes; refusing it"
        }
        $in = $resp.GetResponseStream()
        $out = [System.IO.FileStream]::new($Path, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        $buf = [byte[]]::new(65536)
        $total = [long]0
        while ($true) {
            $n = $in.Read($buf, 0, $buf.Length)
            if ($n -le 0) { break }
            $total += $n
            if ($total -gt $MaxDownloadBytes) {
                return "download of $Url is larger than $MaxDownloadBytes bytes; refusing it"
            }
            if ($watch.Elapsed.TotalSeconds -gt 300) {
                return "download of $Url took longer than 300 s; refusing it"
            }
            $out.Write($buf, 0, $n)
        }
        return $null
    } catch {
        return "cannot download $Url"
    } finally {
        if ($out) { $out.Dispose() }
        if ($in) { $in.Dispose() }
        if ($resp) { $resp.Close() }
    }
}

$bin = $null
try {
    # --- locate the plugin ---------------------------------------------------
    $selfDir = [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($PSCommandPath))
    $root = [IO.Path]::GetDirectoryName($selfDir)
    $manifest = [IO.Path]::Combine($root, '.claude-plugin', 'plugin.json')
    $version = $null
    try {
        $m = [regex]::Match([IO.File]::ReadAllText($manifest), '"version"\s*:\s*"([^"]*)"')
        if ($m.Success) { $version = $m.Groups[1].Value }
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
    foreach ($dir in $keptPath) {
        try {
            $candidate = [IO.Path]::Combine($dir, $exeName)
            if (-not (Test-Runnable $candidate)) { continue }
            $realDir = [IO.Path]::GetFullPath($dir).TrimEnd('\', '/')
        } catch {
            continue
        }
        if ($realDir -eq $selfDir.TrimEnd('\', '/')) { continue }
        if (Test-Version $candidate $version 1000) { $bin = $candidate; break }
    }

    if (-not $bin) {
        # --- 2. the verified cache -------------------------------------------
        $sumsFile = [IO.Path]::Combine($selfDir, 'checksums.txt')
        if (-not [IO.File]::Exists($sumsFile)) { Stop-Launcher "cannot read pinned checksums $sumsFile" }
        $pinned = $null
        foreach ($line in [IO.File]::ReadAllLines($sumsFile)) {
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
            $cacheRoot = [IO.Path]::Combine($homeDir, '.cache')
        }
        $nameDir = [IO.Path]::Combine($cacheRoot, $Name)
        $cacheDir = [IO.Path]::Combine($nameDir, $version)
        $cached = [IO.Path]::Combine($cacheDir, $exeName)

        # An existing cache directory that is a link, belongs to someone else,
        # or is writable by others is not used at all.
        foreach ($d in @($nameDir, $cacheDir)) {
            if (([IO.Directory]::Exists($d) -or [IO.File]::Exists($d)) -and -not (Test-PrivateDir $d)) {
                Stop-Launcher "cache directory $d is not a private directory of this user; not using it"
            }
        }

        if ([IO.File]::Exists($cached)) {
            # Private before hashed: a copy another user owns or others can
            # write is deleted, not run. One that is looser than 0700 but
            # unwritable (the 0755 of earlier launchers) is set to 0700 once
            # its hash matched; if that fails it is not run.
            if ((Test-PrivateFile $cached) -and (Test-Runnable $cached) -and (Get-Sha256 $cached) -eq $pinned) {
                $bin = $cached
                if (-not $onWindows -and -not (Test-OwnerOnly $cached)) {
                    $tightened = $false
                    try {
                        & chmod 700 $cached 2>$null
                        $tightened = ($LASTEXITCODE -eq 0)
                    } catch { }
                    if (-not $tightened) { Stop-Launcher "cannot set the mode of $cached to 0700; not run" }
                }
            } else {
                # stale, altered or writable copy: fetch a fresh one
                Remove-Quietly $cached
            }
        }

        if (-not $bin) {
            # --- 3. download, verify, cache ----------------------------------
            if ($HookMode) { Stop-Launcher "no verified $asset cached or on PATH; hook not forwarded (hook never downloads)" }
            $overridden = [bool]$env:SPECWAVE_RELEASE_BASE_URL
            $base = if ($overridden) { $env:SPECWAVE_RELEASE_BASE_URL } else { $DefaultBase }
            $url = "$base/v$version/$asset"
            try {
                $null = [IO.Directory]::CreateDirectory($cacheDir)
                if (-not $onWindows) {
                    & chmod 700 $nameDir $cacheDir 2>$null
                    if ($LASTEXITCODE -ne 0) { throw 'chmod failed' }
                }
            } catch {
                Stop-Launcher "cannot create cache directory $cacheDir"
            }
            foreach ($d in @($nameDir, $cacheDir)) {
                if (-not (Test-PrivateDir $d)) { Stop-Launcher "cache directory $d is not a private directory of this user; not using it" }
            }
            # Keep the extension: Windows runs only .exe files as programs.
            $tmp = [IO.Path]::Combine($cacheDir, ".$Name.download." + [Guid]::NewGuid().ToString('N') + $ext)
            # Every step after the download records its failure in $problem,
            # and the finally block deletes the temp file whatever happens, so
            # no .specwave.download.* file is left in the cache. Stop-Launcher
            # (which exits) runs only after that cleanup.
            $problem = $null
            try {
                $problem = Save-Download $url $tmp $overridden
                if (-not $problem) {
                    try {
                        $got = Get-Sha256 $tmp
                    } catch {
                        $got = $null
                        $problem = "cannot compute the SHA-256 of the downloaded $asset"
                    }
                    if (-not $problem -and $got -ne $pinned) {
                        $problem = "checksum mismatch for ${asset}: got $got, pinned $pinned; deleted it and will not run it"
                    }
                }
                if (-not $problem -and -not $onWindows) {
                    try {
                        & chmod 700 $tmp 2>$null
                        if ($LASTEXITCODE -ne 0) { $problem = "cannot make $tmp executable" }
                    } catch {
                        $problem = "cannot make $tmp executable"
                    }
                }
                # A first run may wait for an OS security scan, so the new binary gets 10 s.
                if (-not $problem -and -not (Test-Version $tmp $version 10000)) {
                    $problem = "downloaded $asset verified but does not run here or is not version $version"
                }
                if (-not $problem) {
                    try {
                        # Atomic either way: Replace swaps an existing file, Move renames.
                        if ([IO.File]::Exists($cached)) {
                            [IO.File]::Replace($tmp, $cached, $null)
                        } else {
                            [IO.File]::Move($tmp, $cached)
                        }
                        $bin = $cached
                    } catch {
                        $problem = "cannot move the verified binary into $cacheDir"
                    }
                }
            } catch {
                $problem = "unexpected error after downloading ${asset}: $($_.Exception.Message)"
            } finally {
                Remove-Quietly $tmp
            }
            if ($problem) { Stop-Launcher $problem }
        }
    }
} catch {
    Stop-Launcher "unexpected error: $($_.Exception.Message)"
}

$env:SPECWAVE_LAUNCHER_PROBE = $null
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
