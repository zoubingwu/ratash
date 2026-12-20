//! Windows Runtime Bundle ingress. Only the unprivileged client opens user
//! paths. The service receives bounded bytes and uses its own pinned binaries.
use std::fs::{self, File};
use std::io::{self, Read, Write};
use std::path::{Component, Path};

use crate::constants::{
    EFFECTIVE_CONFIGURATION_MAX_BYTES, MIHOMO_BINARY_MAX_BYTES, PROFILE_RESPONSE_MAX_BYTES,
    RUNTIME_CORE_EXECUTABLE_NAME,
};
use crate::core::{CoreRuntimeError, CoreRuntimeErrorKind, RuntimeBundle};
use crate::digest::sha256_hex;
use crate::geodata::updates::snapshot;
use crate::production::{BUNDLED_GEODATA_PATH, BUNDLED_MIHOMO_PATH};
use crate::service::RuntimeManifestV1;

const MANIFEST_LIMIT: usize = 64 * 1024;

pub(super) enum BundleIngressError {
    Invalid,
}

impl BundleIngressError {
    pub(super) fn into_core(self) -> CoreRuntimeError {
        CoreRuntimeError::new(
            CoreRuntimeErrorKind::InvalidBundle,
            "Invalid Runtime Generation",
        )
    }
}

fn validate_manifest(bytes: &[u8]) -> io::Result<RuntimeManifestV1> {
    let manifest: RuntimeManifestV1 = serde_json::from_slice(bytes)?;
    let mut total = 0usize;
    for file in &manifest.provider_files {
        let path = Path::new(&file.path);
        if file.size > PROFILE_RESPONSE_MAX_BYTES as u64
            || file.path.is_empty()
            || file.path.contains(':')
            || !path
                .components()
                .all(|part| matches!(part, Component::Normal(_)))
            || file.path.split(['/', '\\']).any(|s| {
                let stem = s
                    .split('.')
                    .next()
                    .unwrap_or_default()
                    .trim()
                    .to_ascii_uppercase();
                s.is_empty()
                    || s.ends_with(['.', ' '])
                    || matches!(
                        stem.as_str(),
                        "CON" | "PRN" | "AUX" | "NUL" | "CONIN$" | "CONOUT$"
                    )
                    || (stem.len() == 4 && (stem.starts_with("COM") || stem.starts_with("LPT")))
            })
        {
            return Err(io::ErrorKind::InvalidData.into());
        }
        total = total
            .checked_add(file.size as usize)
            .ok_or(io::ErrorKind::InvalidData)?;
        if total > EFFECTIVE_CONFIGURATION_MAX_BYTES {
            return Err(io::ErrorKind::InvalidData.into());
        }
    }
    Ok(manifest)
}

fn send_file(writer: &mut impl Write, path: &Path, limit: usize) -> io::Result<Vec<u8>> {
    let file = File::open(path)?;
    let mut data = Vec::new();
    file.take(limit as u64 + 1).read_to_end(&mut data)?;
    if data.len() > limit {
        return Err(io::ErrorKind::InvalidData.into());
    }
    writer.write_all(&(data.len() as u32).to_le_bytes())?;
    writer.write_all(&data)?;
    Ok(data)
}

pub(super) fn send(writer: &mut impl Write, root: &Path) -> io::Result<()> {
    let bytes = send_file(writer, &root.join("manifest.json"), MANIFEST_LIMIT)?;
    let manifest = validate_manifest(&bytes)?;
    send_file(
        writer,
        &root.join("config.yaml"),
        EFFECTIVE_CONFIGURATION_MAX_BYTES,
    )?;
    for file in manifest.provider_files {
        send_file(writer, &root.join(file.path), file.size as usize)?;
    }
    writer.flush()
}

fn receive_file(
    reader: &mut impl Read,
    dest: &Path,
    limit: usize,
    expected: &str,
) -> io::Result<Vec<u8>> {
    let mut len = [0; 4];
    reader.read_exact(&mut len)?;
    let length = u32::from_le_bytes(len) as usize;
    if length > limit {
        return Err(io::ErrorKind::InvalidData.into());
    }
    let mut bytes = vec![0; length];
    reader.read_exact(&mut bytes)?;
    if sha256_hex(&bytes) != expected {
        return Err(io::ErrorKind::InvalidData.into());
    }
    let mut file = File::create_new(dest)?;
    file.write_all(&bytes)?;
    file.sync_all()?;
    Ok(bytes)
}

pub(super) fn receive(
    reader: &mut impl Read,
    root: &Path,
    bundle: &RuntimeBundle,
    geo: Option<&crate::geodata::updates::Selection>,
) -> Result<RuntimeBundle, CoreRuntimeError> {
    let pending = root.with_file_name(format!(".staging-{}", uuid::Uuid::new_v4()));
    let target = root.join(format!("generation-{:020}", bundle.generation.0));
    let result = (|| -> io::Result<()> {
        fs::create_dir(&pending)?;
        let manifest = receive_file(
            reader,
            &pending.join("manifest.json"),
            MANIFEST_LIMIT,
            &bundle.manifest_sha256,
        )?;
        let manifest = validate_manifest(&manifest)?;
        receive_file(
            reader,
            &pending.join("config.yaml"),
            EFFECTIVE_CONFIGURATION_MAX_BYTES,
            &manifest.configuration_sha256,
        )?;
        for provider in manifest.provider_files {
            let path = pending.join(provider.path);
            fs::create_dir_all(path.parent().ok_or(io::ErrorKind::InvalidInput)?)?;
            let bytes = receive_file(reader, &path, provider.size as usize, &provider.sha256)?;
            if bytes.len() != provider.size as usize {
                return Err(io::ErrorKind::InvalidData.into());
            }
        }
        // Retries must resolve to the same immutable generation. The service verifies
        // the existing manifest and all of its files against the request before spawn.
        if target.try_exists()? {
            return Ok(());
        }
        let (digest, _) = crate::installed_asset::stage(
            File::open(BUNDLED_MIHOMO_PATH)?,
            &pending.join(RUNTIME_CORE_EXECUTABLE_NAME),
            0o500,
            MIHOMO_BINARY_MAX_BYTES,
        )?;
        if digest != bundle.mihomo_binary_sha256 {
            return Err(io::ErrorKind::InvalidData.into());
        }
        let (dir, mut data) = snapshot(
            Path::new(BUNDLED_GEODATA_PATH),
            geo.and_then(|g| g.id.as_deref()),
        )?;
        if let Some(geo) = geo {
            data.select(geo.needs);
        }
        data.stage_from(&dir, &pending)
            .map_err(|_| io::ErrorKind::InvalidData)?;
        fs::rename(&pending, &target)
    })();
    if pending.exists() {
        let _ = fs::remove_dir_all(&pending);
    }
    result.map_err(|_| BundleIngressError::Invalid.into_core())?;
    Ok(RuntimeBundle {
        generation_root: target,
        ..bundle.clone()
    })
}
