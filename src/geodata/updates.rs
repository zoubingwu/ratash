//! The installed service owns a read-only cache shared by validation and Core
//! ingress. Callers supply database requirements, never paths, URLs or hashes.
use std::fs::{self, File, OpenOptions};
use std::io::{self, Read, Write};
use std::path::{Path, PathBuf};
use std::sync::{Mutex, mpsc};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use reqwest::{Client, redirect};
use serde::{Deserialize, Serialize};
use uuid::Uuid;

use super::{EXPECTED_ASSETS, GeoDataAsset, GeoDataCatalog, MAX_ASSET_BYTES, Needs, verify_asset};
use crate::digest::is_lower_sha256_hex;
use crate::platform_fs::{check_directory, create_file, sync_directory};
use crate::production::BUNDLED_GEODATA_PATH;

const DOWNLOAD: &str = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest";
const DAY: u64 = 24 * 60 * 60;
const INDEX: &str = "index.json";
const ACTIVE: &str = "active.json";

fn cache_path(root: &Path) -> PathBuf {
    #[cfg(target_os = "linux")]
    if root == Path::new(BUNDLED_GEODATA_PATH) {
        // systemd makes the installation read-only and grants a StateDirectory.
        return PathBuf::from("/var/lib/ratash/geo-cache-v1");
    }
    root.join("cache-v1")
}

fn create_dir(path: &Path) -> io::Result<()> {
    fs::create_dir(path)?;
    #[cfg(unix)]
    fs::set_permissions(path, std::os::unix::fs::PermissionsExt::from_mode(0o755))?;
    Ok(())
}

#[derive(Default, Deserialize, Serialize, Clone)]
pub(crate) struct Index {
    current: Option<String>,
    previous: Option<String>,
    checked: [u64; 4],
}

fn invalid() -> io::Error {
    io::ErrorKind::InvalidData.into()
}

fn trusted_dir(path: &Path) -> io::Result<()> {
    let meta = fs::symlink_metadata(path)?;
    check_directory(&meta)?;
    #[cfg(unix)]
    if std::os::unix::fs::MetadataExt::uid(&meta) != 0 {
        return Err(io::ErrorKind::PermissionDenied.into());
    }
    Ok(())
}

fn read_json<T: serde::de::DeserializeOwned>(file: &Path) -> io::Result<T> {
    let mut bytes = Vec::new();
    File::open(file)?.take(8193).read_to_end(&mut bytes)?;
    if bytes.len() > 8192 {
        return Err(invalid());
    }
    Ok(serde_json::from_slice(&bytes)?)
}

fn publish<T: Serialize>(root: &Path, name: &str, value: &T) -> io::Result<()> {
    let temp = root.join(format!(".{name}.new"));
    if temp.try_exists()? {
        fs::remove_file(&temp)?;
    }
    let mut out = create_file(&mut OpenOptions::new(), 0o644).open(&temp)?;
    #[cfg(unix)]
    out.set_permissions(std::os::unix::fs::PermissionsExt::from_mode(0o644))?;
    serde_json::to_writer(&out, value)?;
    out.flush()?;
    out.sync_all()?;
    drop(out);
    fs::rename(temp, root.join(name))?;
    sync_directory(root)
}

fn valid_id(id: &str) -> bool {
    Uuid::parse_str(id).is_ok_and(|value| value.to_string() == id)
}

pub(crate) fn snapshot(root: &Path, id: Option<&str>) -> io::Result<(PathBuf, GeoDataCatalog)> {
    let Some(id) = id else {
        return Ok((
            root.into(),
            GeoDataCatalog::offline().map_err(|_| invalid())?,
        ));
    };
    if !valid_id(id) {
        return Err(invalid());
    }
    let cache = cache_path(root);
    let dir = cache.join(id);
    for path in [root, &cache, &dir] {
        trusted_dir(path)?;
    }
    if !available_ids(root, &index(root)).any(|candidate| candidate == id) {
        return Err(invalid());
    }
    let catalog: GeoDataCatalog = read_json(&dir.join("assets.json"))?;
    if !covers(&catalog, Needs::OFFLINE)
        || !(2..=4).contains(&catalog.assets.len())
        || !catalog.assets.iter().all(|a| {
            EXPECTED_ASSETS.iter().any(|(name, _)| *name == a.file_name)
                && (1..=MAX_ASSET_BYTES).contains(&a.size)
                && is_lower_sha256_hex(&a.sha256)
        })
        || !catalog
            .assets
            .windows(2)
            .all(|w| w[0].file_name < w[1].file_name)
    {
        return Err(invalid());
    }
    Ok((dir, catalog))
}

fn covers(catalog: &GeoDataCatalog, needs: Needs) -> bool {
    EXPECTED_ASSETS.iter().all(|(name, _)| {
        !needs.includes(name) || catalog.assets.iter().any(|a| a.file_name == *name)
    })
}

#[derive(Default, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct Selection {
    pub id: Option<String>,
    pub needs: Needs,
}

fn active(root: &Path) -> Selection {
    read_json(&cache_path(root).join(ACTIVE)).unwrap_or_default()
}

pub(crate) fn applied(selection: &Selection) -> io::Result<()> {
    let cache = cache_path(Path::new(BUNDLED_GEODATA_PATH));
    trusted_dir(&cache)?;
    publish(&cache, ACTIVE, selection)
}

fn available_ids(root: &Path, state: &Index) -> impl Iterator<Item = String> {
    let pin = active(root)
        .id
        .filter(|id| Some(id) != state.current.as_ref() && Some(id) != state.previous.as_ref());
    [state.current.clone(), state.previous.clone(), pin]
        .into_iter()
        .flatten()
}

pub(crate) fn candidates(
    root: &Path,
    needs: Needs,
    index: &Index,
) -> impl Iterator<Item = (Option<String>, PathBuf, GeoDataCatalog)> {
    available_ids(root, index)
        .map(Some)
        .chain(std::iter::once(None))
        .filter_map(move |id| {
            let (path, mut catalog) = snapshot(root, id.as_deref()).ok()?;
            catalog.select(needs);
            covers(&catalog, needs).then_some((id, path, catalog))
        })
}

pub(crate) fn prepare(root: &Path, needs: Needs) -> Result<Index, super::GeoDataError> {
    if needs == Needs::default() {
        return Ok(Index::default());
    }
    let initial = index(root);
    let ready = candidates(root, needs, &initial).next().is_some();
    if crate::production::prepare_geo_data(needs).is_err() && !ready {
        return Err(super::GeoDataError::InvalidAsset);
    }
    Ok(index(root))
}

const MARKER: &str = ".ratash-geo";
pub(crate) fn record(root: &Path, selection: Selection) -> Result<(), super::GeoDataError> {
    publish(root, MARKER, &selection).map_err(|_| super::GeoDataError::Io)
}

pub(crate) fn validated(root: &Path) -> io::Result<Option<Selection>> {
    let path = root.join(MARKER);
    if !path.try_exists()? {
        return Ok(None);
    }
    if !fs::symlink_metadata(&path)?.is_file() {
        return Err(invalid());
    }
    read_json(&path).map(Some)
}

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs()
}

impl Index {
    fn due(&self, needs: Needs, time: u64) -> bool {
        EXPECTED_ASSETS
            .iter()
            .enumerate()
            .any(|(i, (name, _))| needs.includes(name) && self.due_at(i, time))
    }

    fn due_at(&self, i: usize, time: u64) -> bool {
        let checked = self.checked[i];
        checked == 0 || checked > time || time - checked >= DAY
    }
}

fn index(root: &Path) -> Index {
    read_json(&cache_path(root).join(INDEX)).unwrap_or_default()
}

// A single background worker handles both first use and timed checks. When a
// usable copy exists, neither validation nor the foreground waits for a refresh.
static WORKER: Mutex<Option<mpsc::SyncSender<Request>>> = Mutex::new(None);
struct Request {
    needs: Option<Needs>,
    reply: mpsc::SyncSender<io::Result<bool>>,
}

pub(crate) fn request(needs: Option<Needs>) -> io::Result<bool> {
    let root = Path::new(BUNDLED_GEODATA_PATH);
    let ready = needs.is_some_and(|n| candidates(root, n, &index(root)).next().is_some());
    let mut worker_tx = WORKER.lock().map_err(|_| invalid())?;
    if worker_tx.is_none() {
        trusted_dir(root)?;
        let cache = cache_path(root);
        if !cache.try_exists()? {
            create_dir(&cache)?;
        }
        trusted_dir(&cache)?;
        if !cache.join(INDEX).try_exists()? {
            publish(&cache, INDEX, &Index::default())?;
        }
        let (tx, rx) = mpsc::sync_channel(4);
        std::thread::Builder::new()
            .name("ratash-geo".into())
            .spawn(move || worker(rx))?;
        *worker_tx = Some(tx);
    }
    let (reply, rx) = mpsc::sync_channel(1);
    worker_tx
        .as_ref()
        .ok_or_else(invalid)?
        .try_send(Request { needs, reply })
        .map_err(|_| invalid())?;
    drop(worker_tx);
    if ready {
        return Ok(false);
    }
    rx.recv_timeout(Duration::from_secs(36))
        .map_err(|_| invalid())?
}

fn worker(rx: mpsc::Receiver<Request>) {
    let root = Path::new(BUNDLED_GEODATA_PATH);
    let mut failed = None;
    let hour = Duration::from_secs(3600);
    let mut deadline = Instant::now() + hour;
    loop {
        let request = match rx.recv_timeout(deadline.saturating_duration_since(Instant::now())) {
            Ok(req) => Some(req),
            Err(mpsc::RecvTimeoutError::Timeout) => {
                deadline = Instant::now() + hour;
                None
            }
            Err(_) => return,
        };
        let manual = request.as_ref().is_some_and(|r| r.needs.is_none());
        let needs = request
            .as_ref()
            .and_then(|r| r.needs)
            .unwrap_or_else(|| active(root).needs);
        let state = index(root);
        let ready = candidates(root, needs, &state).next().is_some();
        let cooling =
            failed.is_some_and(|(n, at): (Needs, Instant)| needs == n && at.elapsed() < hour);
        let result = if needs == Needs::default()
            || (!manual && ready && (cooling || !state.due(needs, now())))
        {
            Ok(false)
        } else {
            let result = refresh(root, needs, state, manual);
            failed = result.is_err().then(|| (needs, Instant::now()));
            result
        };
        if let Some(req) = request {
            let _ = req.reply.send(result);
        }
    }
}

fn refresh(root: &Path, needs: Needs, old: Index, manual: bool) -> io::Result<bool> {
    trusted_dir(root)?;
    let cache = cache_path(root);
    trusted_dir(&cache)?;
    let rt = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()?;
    let result = rt.block_on(async {
        tokio::time::timeout(
            Duration::from_secs(32),
            fetch(root, &cache, needs, old, manual),
        )
        .await
        .map_err(|_| io::ErrorKind::TimedOut)?
    });
    prune(root, &cache);
    result
}

fn prune(root: &Path, cache: &Path) {
    // Includes incomplete generations left by a timeout or interrupted write.
    // Never interpret an unreadable index as authorization to delete every copy.
    if let Ok(state) = read_json::<Index>(&cache.join(INDEX))
        && let Ok(entries) = fs::read_dir(cache)
    {
        let retained: Vec<_> = available_ids(root, &state).collect();
        for item in entries.flatten() {
            if let Some(id) = item.file_name().to_str()
                && valid_id(id)
                && !retained.iter().any(|v| v == id)
            {
                let _ = fs::remove_dir_all(item.path());
            }
        }
    }
}

fn http() -> io::Result<Client> {
    Client::builder()
        .https_only(true)
        .no_proxy()
        .user_agent(concat!("Ratash/", env!("CARGO_PKG_VERSION")))
        .connect_timeout(Duration::from_secs(6))
        .timeout(Duration::from_secs(24))
        .redirect(redirect::Policy::custom(|a| {
            if a.previous().len() < 3
                && matches!(
                    a.url().host_str(),
                    Some("release-assets.githubusercontent.com" | "objects.githubusercontent.com")
                )
            {
                a.follow()
            } else {
                a.stop()
            }
        }))
        .build()
        .map_err(io::Error::other)
}

async fn get(client: &Client, url: &str, limit: u64, mut out: impl Write) -> io::Result<()> {
    let mut response = client.get(url).send().await.map_err(io::Error::other)?;
    if response.status() != reqwest::StatusCode::OK
        || response.content_length().is_some_and(|len| len > limit)
    {
        return Err(invalid());
    }
    let mut remaining = limit;
    while let Some(chunk) = response.chunk().await.map_err(io::Error::other)? {
        remaining = remaining
            .checked_sub(chunk.len() as u64)
            .ok_or_else(invalid)?;
        out.write_all(&chunk)?;
    }
    Ok(())
}

fn checksum<'a>(bytes: &'a [u8], name: &str) -> io::Result<&'a str> {
    let mut fields = std::str::from_utf8(bytes)
        .map_err(|_| invalid())?
        .split_ascii_whitespace();
    let hash = fields
        .next()
        .filter(|hash| is_lower_sha256_hex(hash))
        .ok_or_else(invalid)?;
    if fields.next() != Some(name) || fields.next().is_some() {
        return Err(invalid());
    }
    Ok(hash)
}

async fn fetch(
    root: &Path,
    cache: &Path,
    needs: Needs,
    mut old: Index,
    manual: bool,
) -> io::Result<bool> {
    let client = http()?;
    let (source, previous) =
        snapshot(root, old.current.as_deref()).or_else(|_| snapshot(root, None))?;
    let pinned = GeoDataCatalog::bundled().map_err(|_| invalid())?;
    let mut catalog = previous.clone();
    let time = now();
    let first_use = !covers(&previous, needs);
    let id = Uuid::new_v4().to_string();
    let dir = cache.join(&id);
    let mut changed = false;
    for (i, (name, remote)) in EXPECTED_ASSETS.into_iter().enumerate() {
        if !needs.includes(name) {
            continue;
        }
        let current = previous.assets.iter().find(|a| a.file_name == name);
        // Do not delay the first connection to refresh already installed files.
        if current.is_some() && !manual && (first_use || !old.due_at(i, time)) {
            continue;
        }
        // Older installers already shipped both optional databases.
        let legacy = &pinned.assets[i];
        if current.is_none() && !manual && verify_asset(root, legacy).is_ok() {
            if !changed {
                create_dir(&dir)?;
                changed = true;
            }
            crate::installed_asset::stage(
                File::open(root.join(name))?,
                &dir.join(name),
                0o644,
                legacy.size as usize,
            )?;
            catalog.assets.push(legacy.clone());
            continue;
        }

        let url = format!("{DOWNLOAD}/{remote}");
        let mut bytes = Vec::new();
        get(&client, &format!("{url}.sha256sum"), 256, &mut bytes).await?;
        let hash = checksum(&bytes, remote)?;
        old.checked[i] = time;
        if current.is_some_and(|asset| asset.sha256 == hash && verify_asset(&source, asset).is_ok())
        {
            continue;
        }

        if !changed {
            create_dir(&dir)?;
            changed = true;
        }
        let mut file = create_file(&mut OpenOptions::new(), 0o644).open(dir.join(name))?;
        get(&client, &url, MAX_ASSET_BYTES, &mut file).await?;
        #[cfg(unix)]
        file.set_permissions(std::os::unix::fs::PermissionsExt::from_mode(0o644))?;
        file.sync_all()?;
        let asset = GeoDataAsset {
            file_name: name.into(),
            size: file.metadata()?.len(),
            sha256: hash.into(),
        };
        drop(file);
        catalog.assets.retain(|a| a.file_name != name);
        catalog.assets.push(asset);
    }
    if changed {
        commit_snapshot(&source, cache, &id, catalog)?;
        old.previous = old.current.replace(id);
    }
    publish(cache, INDEX, &old)?;
    Ok(changed)
}

fn commit_snapshot(
    source: &Path,
    cache: &Path,
    id: &str,
    mut catalog: GeoDataCatalog,
) -> io::Result<()> {
    let dir = cache.join(id);
    catalog.assets.sort_by(|a, b| a.file_name.cmp(&b.file_name));
    for asset in &catalog.assets {
        let name = asset.file_name();
        let dest = dir.join(name);
        if dest.try_exists()? {
            if asset.size == 0 || verify_asset(&dir, asset).is_err() {
                return Err(invalid());
            }
        } else {
            let (digest, len) = crate::installed_asset::stage(
                File::open(source.join(name))?,
                &dest,
                0o644,
                asset.size as usize,
            )?;
            if digest != asset.sha256 || len != asset.size {
                return Err(invalid());
            }
        }
    }
    publish(&dir, "assets.json", &catalog)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn checksum_and_refresh_deadlines_are_per_database() {
        let hash = "a".repeat(64);
        let bytes = format!("{hash}  country.mmdb\n");
        assert_eq!(checksum(bytes.as_bytes(), "country.mmdb").unwrap(), hash);
        assert!(checksum(bytes.as_bytes(), "geoip.dat").is_err());
        assert!(checksum(b"invalid  geoip.dat", "geoip.dat").is_err());

        let mut state = Index::default();
        state.checked[1] = DAY;
        let country = Needs::from_yaml("rules: ['GEOIP,CN,DIRECT']").unwrap();
        assert!(!state.due(country, DAY * 2 - 1));
        assert!(state.due(country, DAY * 2));
        assert!(state.due(country, DAY - 1));
        assert!(state.due(Needs::OFFLINE, DAY));
    }

    #[test]
    fn corrupt_download_cannot_replace_the_current_or_active_snapshot() {
        let root = std::env::temp_dir().join(Uuid::new_v4().to_string());
        let cache = cache_path(&root);
        let [live, current, pending] = std::array::from_fn(|_| Uuid::new_v4().to_string());
        for id in [&live, &current, &pending] {
            fs::create_dir_all(cache.join(id)).unwrap();
        }
        let state = Index {
            current: Some(current.clone()),
            ..Index::default()
        };
        publish(&cache, INDEX, &state).unwrap();
        let selection = Selection {
            id: Some(live.clone()),
            needs: Needs::OFFLINE,
        };
        publish(&cache, ACTIVE, &selection).unwrap();
        let source = cache.join(&current);
        fs::write(source.join("Country.mmdb"), b"base").unwrap();
        let mut catalog = GeoDataCatalog::offline().unwrap();
        for asset in &mut catalog.assets {
            asset.size = 4;
            asset.sha256 = crate::digest::sha256_hex(b"base");
        }
        let dir = cache.join(&pending);
        fs::write(dir.join("GeoSite.dat"), b"oops").unwrap();
        assert!(commit_snapshot(&source, &cache, &pending, catalog).is_err());
        assert!(!dir.join("assets.json").exists());
        prune(&root, &cache);
        assert!(!dir.exists());
        assert!(cache.join(live).is_dir());
        assert_eq!(index(&root).current, Some(current));
        assert_eq!(fs::read(source.join("Country.mmdb")).unwrap(), b"base");
        fs::remove_dir_all(root).unwrap();
    }
}
