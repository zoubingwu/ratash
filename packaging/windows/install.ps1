param([ValidateSet('install', 'uninstall', 'verify')] [string]$Action = 'install')
$ErrorActionPreference = 'Stop'

if ($Action -ne 'uninstall') {
    $files = @{}
    foreach ($line in Get-Content -LiteralPath "$PSScriptRoot\SHA256SUMS" -Encoding UTF8) {
        if ($line -notmatch '^([a-f0-9]{64})  (.+)$') { throw 'Invalid checksum file.' }
        $files[$Matches[2]] = $Matches[1]
    }
    $hashes = $files.Clone()
    foreach ($file in Get-ChildItem -LiteralPath $PSScriptRoot -File -Recurse -Force) {
        $relative = $file.FullName.Substring($PSScriptRoot.Length + 1).Replace('\', '/')
        if ($relative -eq 'SHA256SUMS') { continue }
        if ($files[$relative] -ne (Get-FileHash -LiteralPath $file.FullName).Hash) {
            throw "Missing or invalid checksum for $relative."
        }
        $files.Remove($relative)
    }
    if ($files.Count -ne 0) { throw 'The archive is incomplete.' }
    if ($Action -eq 'verify') { Write-Output 'Windows payload verified.'; return }
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Open PowerShell as administrator with your desktop account.'
}
if ($env:ProgramFiles -ne 'C:\Program Files' -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64') {
    throw 'This preview requires x64 Windows with the default Program Files directory.'
}
$sid = $identity.User.Value
$root = 'C:\Program Files\Ratash'
$link = Join-Path ([Environment]::GetFolderPath('StartMenu')) 'Programs\Ratash.lnk'
$service = Get-Service -Name RatashCore -ErrorAction SilentlyContinue
if (Test-Path -LiteralPath $root) {
    if (((Get-Item -LiteralPath $root).Attributes -band [IO.FileAttributes]::ReparsePoint) -or
        !(Test-Path -LiteralPath "$root\owner.sid") -or (Get-Content "$root\owner.sid" -Raw).Trim() -ne $sid) {
        throw 'Ratash cannot replace an unmanaged installation or one owned by another user.'
    }
    # The running service shares the CLI executable and is stopped below.
    $servicePid = if ($service) { (Get-CimInstance Win32_Service -Filter "Name='RatashCore'").ProcessId }
    if (Get-Process -Name ratash -ErrorAction SilentlyContinue | Where-Object {
        ($_.Id -ne $servicePid -and $_.Path -eq "$root\ratash.exe") -or $_.Path -eq "$root\desktop\Ratash.exe"
    }) { throw 'Disconnect and quit Ratash before updating or uninstalling.' }
} elseif ($service) {
    throw 'A different RatashCore service already exists.'
}
$stage = $null
try {
    if ($Action -eq 'install') {
        $stage = Join-Path 'C:\Program Files' ("Ratash-stage-" + [guid]::NewGuid())
        New-Item -ItemType Directory -Path $stage | Out-Null
        # The inventory was checked against the original package. Copy only
        # those files, then verify the protected copies before stopping anything.
        foreach ($relative in $hashes.Keys) {
            $source = Join-Path $PSScriptRoot $relative
            $dest = Join-Path $stage $relative
            [IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dest)) | Out-Null
            [IO.File]::Copy($source, $dest)
            if ((Get-FileHash -LiteralPath $dest).Hash -ne $hashes[$relative]) {
                throw "Staged file verification failed for $relative."
            }
        }
    }
    if ($service) {
        Stop-Service -Name RatashCore -ErrorAction Stop
        $service.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))
    }
    if ($Action -eq 'uninstall') {
        if ($service) {
            sc.exe delete RatashCore
            if ($LASTEXITCODE) { throw 'Service removal failed.' }
        }
        if (Test-Path -LiteralPath $link) { Remove-Item -LiteralPath $link -Force }
        if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
        return
    }

    New-Item -ItemType Directory -Force -Path "$root\service" | Out-Null
    icacls.exe "$root\service" /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F'
    if ($LASTEXITCODE) { throw 'Could not restrict the service state directory.' }
    Set-Content -LiteralPath "$root\owner.sid" -Value $sid -Encoding Ascii
    foreach ($item in 'ratash.exe', 'ratash-mihomo.exe', 'desktop', 'geodata', 'licenses', 'skills') {
        Copy-Item -LiteralPath "$stage\$item" -Destination $root -Recurse -Force
    }
} finally {
    if ($stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
}
if (!$service) {
    New-Service -Name RatashCore -DisplayName 'Ratash Core runtime' -StartupType Automatic -BinaryPathName ('"' + $root + '\ratash.exe" __core-service') | Out-Null
}
Start-Service -Name RatashCore
$shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($link)
$shortcut.TargetPath = "$root\desktop\Ratash.exe"
$shortcut.WorkingDirectory = "$root\desktop"
$shortcut.Save()
Write-Output 'Open Ratash from the Start menu to connect.'
