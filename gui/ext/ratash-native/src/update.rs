//! Select a compatible signed UI feed or stage the platform installer from GitHub.
use std::fs::{self, File};
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::{
    Mutex,
    atomic::{AtomicU32, Ordering},
};
use std::time::Duration;

use nsh_core::prelude::JsObject;
use semver::Version;
use serde::Deserialize;
use sha2::{Digest, Sha256};

const LATEST: &str = "https://api.github.com/repos/zoubingwu/ratash/releases/latest";
const RELEASES: &str = "https://github.com/zoubingwu/ratash/releases/download";
const INVALID: &str = "The release information is incomplete or invalid.";
const NETWORK: &str = "Could not reach GitHub Releases. Try again later.";
const DISK: &str = "Could not save the update. Check available disk space.";
const VERIFY: &str = "The downloaded installer did not pass verification.";
const MISSING: &str = "Check for updates again.";
const BUSY: &str = "An update is already in progress.";
const MAX_PACKAGE: u64 = 256 * 1024 * 1024;

#[cfg(target_os = "macos")]
const DESKTOP: &str = "/Applications/Ratash.app/Contents/MacOS/Ratash";
#[cfg(target_os = "linux")]
const DESKTOP: &str = "/usr/local/lib/ratash/desktop/Ratash";
#[cfg(windows)]
const DESKTOP: &str = r"C:\Program Files\Ratash\desktop\Ratash.exe";

#[derive(Deserialize)]
struct Release {
    tag_name: String,
    draft: bool,
    prerelease: bool,
    assets: Vec<Asset>,
}

#[derive(Deserialize)]
struct Asset {
    name: String,
    size: u64,
    digest: Option<String>,
}

#[derive(JsObject, Clone)]
pub struct UpdateInfo {
    version: String,
    package_url: Option<String>,
}

struct Update {
    info: UpdateInfo,
    name: String,
    size: u64,
    hash: String,
    staged: Option<PathBuf>,
}

static UPDATE: Mutex<Option<Update>> = Mutex::new(None);
static PROGRESS: AtomicU32 = AtomicU32::new(0);

pub fn progress() -> u32 {
    PROGRESS.load(Ordering::Relaxed)
}

fn target() -> Result<&'static str, String> {
    match (std::env::consts::OS, std::env::consts::ARCH) {
        ("macos", "aarch64") => Ok("aarch64-apple-darwin.pkg"),
        ("linux", "x86_64") => Ok("x86_64-unknown-linux-gnu.tar.gz"),
        ("linux", "aarch64") => Ok("aarch64-unknown-linux-gnu.tar.gz"),
        ("windows", "x86_64") => Ok("x86_64-pc-windows-msvc.zip"),
        _ => Err("No installer is available for this platform.".into()),
    }
}

fn select(
    bytes: &[u8],
    current: &Version,
    suffix: &str,
    native: Option<&str>,
) -> Result<Option<Update>, String> {
    let release: Release = serde_json::from_slice(bytes).map_err(|_| INVALID)?;
    let version =
        Version::parse(release.tag_name.strip_prefix('v').ok_or(INVALID)?).map_err(|_| INVALID)?;
    if release.draft || release.prerelease || !version.pre.is_empty() || !version.build.is_empty() {
        return Err(INVALID.into());
    }
    if version <= *current {
        return Ok(None);
    }
    let package_url = native.and_then(|id| {
        let manifest = format!("ratash-ui-{id}.json");
        release
            .assets
            .iter()
            .any(|asset| asset.name == manifest)
            .then(|| format!("{RELEASES}/v{version}/{manifest}"))
    });
    let name = format!("ratash-{version}-{suffix}");
    let asset = release
        .assets
        .into_iter()
        .find(|a| a.name == name)
        .ok_or(INVALID)?;
    let hash = asset
        .digest
        .as_deref()
        .and_then(|s| s.strip_prefix("sha256:"))
        .ok_or(INVALID)?;
    if hash.len() != 64
        || !hash.bytes().all(|b| b.is_ascii_hexdigit())
        || !(1..=MAX_PACKAGE).contains(&asset.size)
    {
        return Err(INVALID.into());
    }
    Ok(Some(Update {
        info: UpdateInfo {
            version: version.to_string(),
            package_url,
        },
        name,
        size: asset.size,
        hash: hash.to_ascii_lowercase(),
        staged: None,
    }))
}

fn run<T>(task: impl Future<Output = Result<T, String>>) -> Result<T, String> {
    // NSH runs this worker on the Tokio blocking pool.
    tokio::runtime::Handle::current().block_on(task)
}

async fn fetch(url: &str, seconds: u64) -> Result<reqwest::Response, String> {
    reqwest::Client::builder()
        .https_only(true)
        .user_agent(format!("Ratash/{}", ratash::constants::APP_VERSION))
        .connect_timeout(Duration::from_secs(10))
        .timeout(Duration::from_secs(seconds))
        .build()
        .map_err(|_| NETWORK)?
        .get(url)
        .send()
        .await
        .and_then(reqwest::Response::error_for_status)
        .map_err(|_| NETWORK.into())
}

fn require_installed() -> Result<(), String> {
    if std::env::current_exe().as_deref().ok() != Some(Path::new(DESKTOP)) {
        return Err("Open the installed copy of Ratash to update it.".into());
    }
    Ok(())
}

pub fn check(current: &str) -> Result<Option<UpdateInfo>, String> {
    require_installed()?;
    let mut slot = UPDATE.try_lock().map_err(|_| BUSY)?;
    *slot = None;
    let current = Version::parse(current)
        .map_err(|_| INVALID)?
        .max(Version::parse(ratash::constants::APP_VERSION).map_err(|_| INVALID)?);
    let suffix = target()?;
    *slot = run(async {
        let mut response = fetch(LATEST, 15).await?;
        let mut bytes = Vec::new();
        while let Some(chunk) = response.chunk().await.map_err(|_| NETWORK)? {
            if bytes.len() + chunk.len() > 1024 * 1024 {
                return Err(INVALID.into());
            }
            bytes.extend_from_slice(&chunk);
        }
        select(&bytes, &current, suffix, option_env!("RATASH_NATIVE_ID"))
    })?;
    Ok(slot.as_ref().map(|u| u.info.clone()))
}

fn verified(file: &Path, update: &Update) -> bool {
    let Ok(mut input) = File::open(file) else {
        return false;
    };
    if !input
        .metadata()
        .is_ok_and(|m| m.is_file() && m.len() == update.size)
    {
        return false;
    }
    let mut hash = Sha256::new();
    let mut buffer = [0; 65536];
    let mut remaining = update.size;
    while remaining > 0 {
        let length = buffer.len().min(remaining as usize);
        if input.read_exact(&mut buffer[..length]).is_err() {
            return false;
        }
        hash.update(&buffer[..length]);
        remaining -= length as u64;
    }
    let mut digest = String::with_capacity(64);
    for byte in hash.finalize() {
        use std::fmt::Write;
        let _ = write!(digest, "{byte:02x}");
    }
    digest == update.hash
}

async fn transfer(update: &Update, file: &Path) -> Result<(), String> {
    let url = format!("{RELEASES}/v{}/{}", update.info.version, update.name);
    let mut response = fetch(&url, 300).await?;
    let mut out = File::create_new(file).map_err(|_| DISK)?;
    let mut received = 0;
    while let Some(chunk) = response.chunk().await.map_err(|_| NETWORK)? {
        received += chunk.len() as u64;
        if received > update.size {
            return Err(VERIFY.into());
        }
        out.write_all(&chunk).map_err(|_| DISK)?;
        PROGRESS.store((100 * received / update.size) as u32, Ordering::Relaxed);
    }
    if received != update.size {
        return Err(VERIFY.into());
    }
    out.sync_all().map_err(|_| DISK.into())
}

pub fn download() -> Result<(), String> {
    let mut slot = UPDATE.try_lock().map_err(|_| BUSY)?;
    let update = slot.as_mut().ok_or(MISSING)?;
    PROGRESS.store(0, Ordering::Relaxed);
    let stage = ratash::lifecycle::StatePaths::discover()
        .map_err(|_| DISK)?
        .root
        .join("updates");
    let mut builder = fs::DirBuilder::new();
    #[cfg(unix)]
    std::os::unix::fs::DirBuilderExt::mode(&mut builder, 0o700);
    builder.recursive(true).create(&stage).map_err(|_| DISK)?;
    let lock = File::options()
        .write(true)
        .create(true)
        .truncate(false)
        .open(stage.join("lock"))
        .map_err(|_| DISK)?;
    lock.try_lock().map_err(|_| BUSY)?;
    let file = stage.join(target()?);
    if !verified(&file, update) {
        if file.exists() {
            fs::remove_file(&file).map_err(|_| DISK)?;
        }
        if let Err(error) = run(transfer(update, &file)) {
            let _ = fs::remove_file(&file);
            return Err(error);
        }
        if !verified(&file, update) {
            let _ = fs::remove_file(&file);
            return Err(VERIFY.into());
        }
    }
    PROGRESS.store(100, Ordering::Relaxed);
    #[cfg(target_os = "macos")]
    {
        let output = Command::new("/usr/sbin/pkgutil")
            .arg("--check-signature")
            .arg(&file)
            .env("LC_ALL", "C")
            .output()
            .map_err(|_| VERIFY)?;
        if !output.status.success()
            || !String::from_utf8_lossy(&output.stdout).lines().any(|line| {
                line.trim_start().starts_with("1. Developer ID Installer: ")
                    && line.ends_with(" (7XHD3254Y2)")
            })
            || !Command::new("/usr/sbin/spctl")
                .args(["--assess", "--type", "install"])
                .arg(&file)
                .status()
                .is_ok_and(|s| s.success())
        {
            return Err(VERIFY.into());
        }
    }
    update.staged = Some(stage);
    Ok(())
}

pub fn install(reconnect: bool) -> Result<(), String> {
    require_installed()?;
    let mut slot = UPDATE.try_lock().map_err(|_| BUSY)?;
    let update = slot.as_mut().ok_or(MISSING)?;
    #[cfg(target_os = "linux")]
    if !Path::new("/usr/bin/pkexec").is_file() {
        return Err("Install polkit or use the manual Linux installer.".into());
    }
    let stage = update.staged.as_ref().ok_or(MISSING)?;
    if !verified(&stage.join(target()?), update) {
        return Err(VERIFY.into());
    }
    #[cfg(unix)]
    let mut helper = {
        use std::os::unix::process::CommandExt;
        let mut cmd = Command::new("/bin/sh");
        cmd.process_group(0)
            .args(["-c", include_str!("update.sh"), "ratash-update"]);
        cmd
    };
    #[cfg(windows)]
    let mut helper = {
        use std::os::windows::process::CommandExt;
        let mut cmd = Command::new(r"C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe");
        cmd.creation_flags(0x08000000).args([
            "-NoProfile",
            "-NonInteractive",
            "-Command",
            include_str!("update.ps1"),
        ]);
        cmd
    };
    helper
        .current_dir(stage)
        .env("RATASH_UPDATE_PID", std::process::id().to_string())
        .env("RATASH_UPDATE_NAME", target()?)
        .env("RATASH_UPDATE_SHA", &update.hash)
        .env("RATASH_UPDATE_RESUME", if reconnect { "yes" } else { "no" })
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|_| "Could not launch the update installer.")?;
    // After the desktop exits the helper owns the download and its cleanup.
    *slot = None;
    Ok(())
}
