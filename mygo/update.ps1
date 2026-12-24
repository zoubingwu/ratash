# Run outside the desktop so the installer can replace its executable.
$ErrorActionPreference = 'Stop'
$root = 'C:\Program Files\Ratash'
$cli = "$root\ratash.exe"
$stage = (Get-Location).Path
$archive = Join-Path $stage $env:RATASH_UPDATE_NAME
$hash = $env:RATASH_UPDATE_SHA
$parent = Get-Process -Id ([int]$env:RATASH_UPDATE_PID) -ErrorAction SilentlyContinue
if ($parent -and !$parent.WaitForExit(30000)) { exit 1 }
Set-Location $root
[Environment]::CurrentDirectory = $root

$install = {
    param($source, $digest)
    $ErrorActionPreference = 'Stop'
    $work = Join-Path 'C:\Program Files' ("Ratash-update-" + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $work | Out-Null
    try {
        $zip = Join-Path $work 'update.zip'
        Copy-Item -LiteralPath $source -Destination $zip
        if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $digest) {
            throw 'Installer verification failed.'
        }
        Expand-Archive -LiteralPath $zip -DestinationPath "$work\package"
        $payload = @(Get-ChildItem -LiteralPath "$work\package" -Directory)
        if ($payload.Count -ne 1) { throw 'Invalid installation package.' }
        $owner = Get-Content -Raw -LiteralPath 'C:\Program Files\Ratash\owner.sid'
        if ($owner.Trim() -ne [Security.Principal.WindowsIdentity]::GetCurrent().User.Value) {
            throw 'Approve the update as the Ratash owner.'
        }
        & 'C:\Program Files\Ratash\ratash.exe' __pause
        if ($LASTEXITCODE -ne 0) { throw 'Could not pause Ratash.' }
        & (Join-Path $payload[0].FullName 'install.ps1') install
    } finally {
        Remove-Item -LiteralPath $work -Force -Recurse
    }
}

$message = ''
try {
    $source = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($archive))
    $command = "& { $install } ([Text.Encoding]::Unicode.GetString([Convert]::FromBase64String('$source'))) '$hash'"
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($command))
    $installer = Start-Process -FilePath "$PSHOME\powershell.exe" -Verb RunAs -PassThru -Wait -ArgumentList @(
        '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'RemoteSigned', '-EncodedCommand', $encoded
    )
    if ($installer.ExitCode -ne 0) { throw 'Installation failed.' }
} catch {
    $message = 'The update was cancelled or could not be installed.'
} finally {
    Remove-Item -LiteralPath $archive -Force -ErrorAction SilentlyContinue
}
& $cli __resume
if ($LASTEXITCODE -ne 0) { $message = 'Could not restore the connection. Open Ratash to reconnect.' }
Start-Process -FilePath "$root\desktop\Ratash.exe" -WorkingDirectory "$root\desktop"
if ($message) {
    Add-Type -AssemblyName PresentationFramework
    [System.Windows.MessageBox]::Show($message, 'Ratash') | Out-Null
}
