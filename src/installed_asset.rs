//! Private generation copies of immutable installer assets. A clone can carry
//! extended attributes, so privileged ingress never uses this for client files.
#[cfg(unix)]
use std::fs::Permissions;
use std::fs::{File, OpenOptions};
use std::io;
#[cfg(unix)]
use std::os::unix::fs::PermissionsExt;
use std::path::Path;

pub(crate) fn stage(
    source: File,
    destination: &Path,
    mode: u32,
    limit: usize,
) -> io::Result<(String, u64)> {
    let (target, digest) = if let Some(target) = clone_file(&source, destination)? {
        // Hash the independent snapshot, even when the volume shares its blocks.
        let digest = crate::digest::sha256_reader_hex_bounded(&target, limit)?;
        (target, digest)
    } else {
        let mut target =
            crate::platform_fs::create_file(&mut OpenOptions::new(), mode).open(destination)?;
        let digest = crate::digest::copy_and_sha256_hex_bounded(source, &mut target, limit)?;
        (target, digest)
    };
    #[cfg(unix)]
    target.set_permissions(Permissions::from_mode(mode))?;
    target.sync_all()?;
    Ok((digest, target.metadata()?.len()))
}

#[cfg(target_os = "macos")]
pub(crate) fn clone_file(source: &File, destination: &Path) -> io::Result<Option<File>> {
    use rustix::fs::{CloneFlags, Mode, OFlags, fclonefileat, openat};

    let parent = File::open(destination.parent().ok_or(io::ErrorKind::InvalidInput)?)?;
    let name = destination.file_name().ok_or(io::ErrorKind::InvalidInput)?;
    if fclonefileat(source, &parent, name, CloneFlags::NOOWNERCOPY).is_err() {
        // Cross-volume and non-cloning filesystems use exclusive creation too.
        return Ok(None);
    }
    let flags = OFlags::RDONLY | OFlags::CLOEXEC | OFlags::NOFOLLOW | OFlags::NONBLOCK;
    let target = File::from(openat(&parent, name, flags, Mode::empty())?);
    if !target.metadata()?.is_file() {
        return Err(io::ErrorKind::InvalidData.into());
    }
    Ok(Some(target))
}

#[cfg(not(target_os = "macos"))]
pub(crate) fn clone_file(_: &File, _: &Path) -> io::Result<Option<File>> {
    Ok(None)
}
