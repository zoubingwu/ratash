//! The service accepts one installer-selected SID. The V1 owner slot is local
//! to this installation. The pipe ACL and peer token carry the full Windows SID.
use std::io;

pub(crate) mod pipe;

pub(crate) fn owner_sid() -> io::Result<String> {
    let sid = std::fs::read_to_string(r"C:\Program Files\Ratash\owner.sid")?;
    let sid = sid.trim();
    if sid.len() > 184 {
        return Err(io::ErrorKind::InvalidData.into());
    }
    ratash_windows::pipe_security("S-1-5-18", sid)?;
    Ok(sid.into())
}

pub(crate) fn controller_security() -> io::Result<String> {
    ratash_windows::pipe_security("S-1-5-18", &owner_sid()?)
}

pub(crate) const DESKTOP_OWNER: u32 = 1;
pub(crate) const SERVICE_PIPE: &str = r"\\.\pipe\ratash-service-v1";
pub(crate) const SERVICE_NAME: &str = "RatashCore";

pub(crate) fn verify_image(pid: u32, expected: &str) -> io::Result<bool> {
    let actual = ratash_windows::image(pid)?;
    Ok(actual
        .as_os_str()
        .eq_ignore_ascii_case(std::ffi::OsStr::new(expected))
        && ratash_windows::file_identity(&actual)?
            == ratash_windows::file_identity(expected.as_ref())?)
}

pub(crate) fn verify_service(pid: u32) -> io::Result<bool> {
    use windows_service::service::{ServiceAccess, ServiceState};
    use windows_service::service_manager::{ServiceManager, ServiceManagerAccess};
    let manager = ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT)
        .map_err(io::Error::other)?;
    let service = manager
        .open_service(SERVICE_NAME, ServiceAccess::QUERY_STATUS)
        .map_err(io::Error::other)?;
    let status = service.query_status().map_err(io::Error::other)?;
    Ok(status.current_state == ServiceState::Running && status.process_id == Some(pid))
}

#[derive(Default)]
pub struct SameUserPeerAuthorizer;

impl SameUserPeerAuthorizer {
    pub fn current() -> Self {
        Self
    }
}
