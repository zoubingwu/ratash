//! File identity and staging primitives for user and service directories.
use std::fs::{self, File, Metadata, OpenOptions};
use std::io;
#[cfg(unix)]
use std::os::unix::fs::{MetadataExt, OpenOptionsExt, PermissionsExt};
#[cfg(windows)]
use std::os::windows::fs::MetadataExt;
use std::path::Path;

pub(crate) fn sync_directory(path: &Path) -> io::Result<()> {
    #[cfg(unix)]
    return File::open(path)?.sync_all();
    // Windows cannot flush a directory handle. Files are flushed before
    // publication. Check that the parent did not turn into a junction.
    #[cfg(windows)]
    check_directory(&fs::symlink_metadata(path)?)
}

pub(crate) fn check_directory(meta: &Metadata) -> io::Result<()> {
    #[cfg(unix)]
    let unsafe_path = meta.mode() & 0o022 != 0;
    #[cfg(windows)]
    let unsafe_path = meta.file_attributes() & 0x400 != 0;
    if !meta.file_type().is_dir() || unsafe_path {
        return Err(io::ErrorKind::PermissionDenied.into());
    }
    Ok(())
}

pub(crate) fn private_directory(path: &Path) -> io::Result<()> {
    #[cfg(unix)]
    return fs::set_permissions(path, fs::Permissions::from_mode(0o700));
    // Inherit the ACL of LocalAppData or the service-only state root.
    #[cfg(windows)]
    check_directory(&fs::symlink_metadata(path)?)
}

pub(crate) fn create_file(options: &mut OpenOptions, mode: u32) -> &mut OpenOptions {
    options.write(true).create_new(true);
    #[cfg(unix)]
    options.mode(mode);
    #[cfg(windows)]
    let _ = mode;
    options
}

pub(crate) fn private_file(meta: &Metadata) -> bool {
    #[cfg(unix)]
    return meta.mode() & 0o077 == 0;
    #[cfg(windows)]
    {
        meta.file_attributes() & 0x400 == 0 && meta.file_type().is_file()
    }
}

pub(crate) fn executable(meta: &Metadata) -> bool {
    #[cfg(unix)]
    return meta.mode() & 0o111 != 0;
    #[cfg(windows)]
    private_file(meta)
}

pub(crate) fn same_file(path: &Path, previous: &Metadata, file: &File) -> io::Result<bool> {
    #[cfg(unix)]
    {
        let _ = path;
        let opened = file.metadata()?;
        Ok(opened.dev() == previous.dev() && opened.ino() == previous.ino())
    }
    #[cfg(windows)]
    {
        Ok(private_file(previous)
            && ratash_windows::file_identity(path)? == ratash_windows::identity(file)?)
    }
}
