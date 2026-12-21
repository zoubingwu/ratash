# Build the x64 desktop preview with the native Windows toolchain.
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
Set-Location (Split-Path $PSScriptRoot)
if ((rustc -vV) -notcontains 'host: x86_64-pc-windows-msvc') {
    throw 'Use the x64 Windows MSVC toolchain.'
}
$version = (Select-String -Path Cargo.toml -Pattern '^version = "([^"]+)"').Matches[0].Groups[1].Value
$name = "ratash-$version-x86_64-pc-windows-msvc"
$tools = Join-Path $PWD 'target\tools'
$work = Join-Path $PWD "target\package-$([guid]::NewGuid())"
$out = Join-Path $work $name
$geo = Join-Path $out 'geodata'
$licenses = Join-Path $out 'licenses'
$dist = Join-Path $PWD 'dist'
New-Item -ItemType Directory -Force -Path $tools, $geo, $licenses, $dist | Out-Null

function Get-PinnedFile($url, $file, $digest) {
    if ((Test-Path -LiteralPath $file) -and (Get-FileHash -LiteralPath $file).Hash -eq $digest) { return }
    curl.exe -fsSL --retry 3 --proto '=https' --proto-redir '=https' -o "$file.partial" $url
    if ((Get-FileHash -LiteralPath "$file.partial").Hash -ne $digest) { throw "Digest mismatch for $file" }
    Move-Item -Force -LiteralPath "$file.partial" -Destination $file
}

$nsh = 'nsh-windows-x86_64.zip'
$nshArchive = Join-Path $tools "0.10.1-$nsh"
Get-PinnedFile "https://github.com/longbridge/nsh/releases/download/v0.10.1/$nsh" $nshArchive '85f8fd4be215834b92863a0fe882bab6fd4a35873017730331e6d3f253d0b896'
Expand-Archive -LiteralPath $nshArchive -DestinationPath "$work\tool"
$tool = (Get-ChildItem "$work\tool" -File -Recurse -Filter 'nsh.exe' | Select-Object -First 1).FullName
if (!$tool) { throw 'Native Shell was not found.' }

cargo build --locked --release --bin ratash
$target = if ($env:CARGO_TARGET_DIR) { $env:CARGO_TARGET_DIR } else { 'target' }
Copy-Item "$target\release\ratash.exe" $out
$env:CARGO_PROFILE_RUNNER_OPT_LEVEL = 's'
$env:CARGO_PROFILE_RUNNER_LTO = 'off'
$env:CARGO_PROFILE_RUNNER_CODEGEN_UNITS = '8'
$build, $env:RATASH_NATIVE_ID = (python scripts/desktop-build.py) -split ' '
& $tool package gui --target windows --build $build --app-version $version --icon "$PWD\gui\assets\ratash.svg" --out "$work\gui"
Move-Item "$work\gui\Ratash" "$out\desktop"
if (!(Test-Path "$out\desktop\Ratash.exe") -or !(Test-Path "$out\desktop\nsh")) {
    throw 'Native Shell did not produce the desktop application.'
}

$core = 'v1.19.28'
$file = "mihomo-windows-amd64-compatible-$core.zip"
Get-PinnedFile "https://github.com/MetaCubeX/mihomo/releases/download/$core/$file" "$tools\$file" '6d8a079d01b3631e73e56b7b42a067afc14f9e3ad99f2880d38bb141cf8fcbe7'
Expand-Archive -LiteralPath "$tools\$file" -DestinationPath "$work\core"
$binary = @(Get-ChildItem "$work\core" -Filter '*.exe' -File -Recurse)
if ($binary.Count -ne 1) { throw 'Unexpected Mihomo archive.' }
Copy-Item -LiteralPath $binary[0].FullName -Destination "$out\ratash-mihomo.exe"
$manifest = "fixtures\mihomo\$core\geodata-manifest.json"
$catalog = Get-Content -Raw $manifest | ConvertFrom-Json
if ($catalog.core_version -ne $core -or $catalog.assets.Count -ne 4) { throw 'Invalid Geo data manifest.' }
foreach ($asset in $catalog.assets) {
    if ($asset.file_name -notin @('Country.mmdb', 'GeoSite.dat')) { continue }
    $path = Join-Path $geo $asset.file_name
    Get-PinnedFile $asset.url $path $asset.sha256
    if ((Get-Item $path).Length -ne $asset.size) { throw "Invalid size for $path" }
}
curl.exe -fsSL --retry 3 "https://raw.githubusercontent.com/MetaCubeX/mihomo/$core/LICENSE" -o "$licenses\Mihomo-GPL-3.0.txt"
curl.exe -fsSL --retry 3 "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$($catalog.source_commit)/LICENSE" -o "$licenses\MetaCubeX-meta-rules-dat-GPL-3.0.txt"
Copy-Item $manifest, 'packaging\macos\GeoData-NOTICE.txt' $licenses
Copy-Item 'packaging\windows\install.ps1' $out

foreach ($exe in @('ratash.exe', 'desktop\Ratash.exe', 'ratash-mihomo.exe')) {
    $pe = [IO.File]::OpenRead((Join-Path $out $exe))
    try {
        $reader = [IO.BinaryReader]::new($pe)
        $pe.Position = 60
        $pe.Position = $reader.ReadUInt32()
        if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne 0x8664) { throw "Expected x64 PE for $exe" }
    } finally { $pe.Dispose() }
}
& "$out\ratash.exe" --version
$hashes = Get-ChildItem $out -File -Recurse -Force | Sort-Object FullName | ForEach-Object {
    (Get-FileHash -LiteralPath $_.FullName).Hash.ToLowerInvariant() + '  ' + $_.FullName.Substring($out.Length + 1).Replace('\', '/')
}
Set-Content "$out\SHA256SUMS" $hashes -Encoding utf8NoBOM
& "$out\install.ps1" verify
$zip = "$dist\$name.zip"
[IO.Compression.ZipFile]::CreateFromDirectory($out, $zip, [IO.Compression.CompressionLevel]::Optimal, $true)
Set-Content "$zip.sha256" ((Get-FileHash $zip).Hash.ToLowerInvariant() + "  $name.zip") -Encoding ascii
