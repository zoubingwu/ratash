//! Win32 handle operations used only by the Windows platform adapters.
#![cfg(windows)]
#![deny(unsafe_op_in_unsafe_fn)]

use std::ffi::OsString;
use std::fs::{File, OpenOptions};
use std::io;
use std::mem::{size_of, size_of_val};
use std::os::windows::ffi::OsStringExt;
use std::os::windows::fs::OpenOptionsExt;
use std::os::windows::io::{AsRawHandle, FromRawHandle, IntoRawHandle, OwnedHandle};
use std::path::{Path, PathBuf};
use std::ptr::{null, null_mut};

use tokio::net::windows::named_pipe::{NamedPipeClient, NamedPipeServer, ServerOptions};
use windows_sys::Win32::Foundation::{ERROR_INVALID_PARAMETER, FILETIME, LocalFree};
use windows_sys::Win32::Security::Authorization::{
    ConvertSidToStringSidW, ConvertStringSecurityDescriptorToSecurityDescriptorW, SDDL_REVISION_1,
};
use windows_sys::Win32::Security::{
    GetTokenInformation, SECURITY_ATTRIBUTES, TOKEN_QUERY, TOKEN_USER, TokenUser,
};
use windows_sys::Win32::Storage::FileSystem::{
    BY_HANDLE_FILE_INFORMATION, FILE_FLAG_BACKUP_SEMANTICS, FILE_FLAG_OPEN_REPARSE_POINT,
    FILE_FLAG_OVERLAPPED, GetFileInformationByHandle, SECURITY_IDENTIFICATION,
};
use windows_sys::Win32::System::JobObjects::{
    AssignProcessToJobObject, CreateJobObjectW, JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION, JobObjectExtendedLimitInformation,
    SetInformationJobObject,
};
use windows_sys::Win32::System::Pipes::{GetNamedPipeClientProcessId, GetNamedPipeServerProcessId};
use windows_sys::Win32::System::Threading::{
    GetProcessTimes, OpenProcess, OpenProcessToken, PROCESS_QUERY_LIMITED_INFORMATION,
    QueryFullProcessImageNameW,
};

fn check(ok: i32) -> io::Result<()> {
    if ok == 0 {
        Err(io::Error::last_os_error())
    } else {
        Ok(())
    }
}

fn process(pid: u32) -> io::Result<OwnedHandle> {
    // SAFETY: The process handle is checked for NULL and transferred to one owner.
    unsafe {
        let raw = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid);
        if raw.is_null() {
            return Err(io::Error::last_os_error());
        }
        Ok(OwnedHandle::from_raw_handle(raw))
    }
}

pub fn start_identity(pid: u32) -> io::Result<Option<String>> {
    let handle = match process(pid) {
        Ok(handle) => handle,
        Err(err) if err.raw_os_error() == Some(ERROR_INVALID_PARAMETER as i32) => return Ok(None),
        Err(err) => return Err(err),
    };
    let [mut creation, mut exit, mut kernel, mut user] = [FILETIME::default(); 4];
    // SAFETY: Each time has independent storage for the lifetime of the process query.
    unsafe {
        check(GetProcessTimes(
            handle.as_raw_handle(),
            &mut creation,
            &mut exit,
            &mut kernel,
            &mut user,
        ))?;
    }
    Ok(
        (exit.dwHighDateTime == 0 && exit.dwLowDateTime == 0).then(|| {
            format!(
                "{:08x}{:08x}",
                creation.dwHighDateTime, creation.dwLowDateTime
            )
        }),
    )
}

pub fn image(pid: u32) -> io::Result<PathBuf> {
    let handle = process(pid)?;
    let mut text = vec![0u16; 32768];
    let mut length = text.len() as u32;
    // SAFETY: The buffer holds length UTF-16 code units, and the API returns the count written.
    unsafe {
        check(QueryFullProcessImageNameW(
            handle.as_raw_handle(),
            0,
            text.as_mut_ptr(),
            &mut length,
        ))?;
    }
    Ok(OsString::from_wide(&text[..length as usize]).into())
}

pub fn user_sid(pid: u32) -> io::Result<String> {
    let process = process(pid)?;
    let mut token = null_mut();
    // SAFETY: The token is owned after success. The aligned buffer holds TOKEN_USER and
    // its SID until the OS has produced a separate, NUL-terminated LocalAlloc string.
    unsafe {
        check(OpenProcessToken(
            process.as_raw_handle(),
            TOKEN_QUERY,
            &mut token,
        ))?;
        let token = OwnedHandle::from_raw_handle(token);
        let mut info = [0usize; 64];
        let mut length = 0;
        check(GetTokenInformation(
            token.as_raw_handle(),
            TokenUser,
            info.as_mut_ptr().cast(),
            size_of_val(&info) as u32,
            &mut length,
        ))?;
        let user = &*info.as_ptr().cast::<TOKEN_USER>();
        let mut sid = null_mut();
        check(ConvertSidToStringSidW(user.User.Sid, &mut sid))?;
        let mut len = 0;
        while *sid.add(len) != 0 {
            len += 1;
        }
        let text = String::from_utf16_lossy(std::slice::from_raw_parts(sid, len));
        LocalFree(sid.cast());
        Ok(text)
    }
}

pub fn client_pid(pipe: &NamedPipeServer) -> io::Result<u32> {
    let mut pid = 0;
    // SAFETY: The borrowed pipe handle remains alive and the PID output is writable.
    unsafe {
        check(GetNamedPipeClientProcessId(pipe.as_raw_handle(), &mut pid))?;
    }
    Ok(pid)
}

pub fn server_pid(pipe: &NamedPipeClient) -> io::Result<u32> {
    let mut pid = 0;
    // SAFETY: The borrowed pipe handle remains alive and the PID output is writable.
    unsafe {
        check(GetNamedPipeServerProcessId(pipe.as_raw_handle(), &mut pid))?;
    }
    Ok(pid)
}

// Omit FILE_CREATE_PIPE_INSTANCE from the desktop user's access to a service pipe.
pub fn pipe_security(server_sid: &str, user_sid: &str) -> io::Result<String> {
    for sid in [server_sid, user_sid] {
        if !sid.starts_with("S-1-") || !sid[4..].bytes().all(|b| b.is_ascii_digit() || b == b'-') {
            return Err(io::ErrorKind::InvalidInput.into());
        }
    }
    Ok(format!(
        "D:P(A;;GA;;;{server_sid})(A;;0x12019b;;;{user_sid})"
    ))
}

pub fn listen(name: &Path, security: &str, first: bool) -> io::Result<NamedPipeServer> {
    let sddl: Vec<u16> = security.encode_utf16().chain([0]).collect();
    let mut attrs = SECURITY_ATTRIBUTES {
        nLength: size_of::<SECURITY_ATTRIBUTES>() as u32,
        ..Default::default()
    };
    // SAFETY: The descriptor allocated by the OS lives until CreateNamedPipe returns.
    // The handle is not inherited and Tokio owns it on success.
    unsafe {
        check(ConvertStringSecurityDescriptorToSecurityDescriptorW(
            sddl.as_ptr(),
            SDDL_REVISION_1,
            &mut attrs.lpSecurityDescriptor,
            null_mut(),
        ))?;
        let result = ServerOptions::new()
            .first_pipe_instance(first)
            .reject_remote_clients(true)
            .create_with_security_attributes_raw(
                name,
                (&mut attrs as *mut SECURITY_ATTRIBUTES).cast(),
            );
        LocalFree(attrs.lpSecurityDescriptor);
        result
    }
}

pub fn connect(name: &Path) -> io::Result<NamedPipeClient> {
    let file = OpenOptions::new()
        .access_mode(0x12019b)
        .custom_flags(FILE_FLAG_OVERLAPPED)
        .security_qos_flags(SECURITY_IDENTIFICATION)
        .open(name)?;
    // SAFETY: This overlapped handle is transferred exactly once, including on error.
    unsafe { NamedPipeClient::from_raw_handle(file.into_raw_handle()) }
}

pub fn identity(file: &File) -> io::Result<(u32, u64)> {
    let mut info = BY_HANDLE_FILE_INFORMATION::default();
    // SAFETY: The query writes one file information record for the borrowed handle.
    unsafe {
        check(GetFileInformationByHandle(file.as_raw_handle(), &mut info))?;
    }
    Ok((
        info.dwVolumeSerialNumber,
        u64::from(info.nFileIndexHigh) << 32 | u64::from(info.nFileIndexLow),
    ))
}

pub fn file_identity(path: &Path) -> io::Result<(u32, u64)> {
    let file = OpenOptions::new()
        .read(true)
        .custom_flags(FILE_FLAG_OPEN_REPARSE_POINT | FILE_FLAG_BACKUP_SEMANTICS)
        .open(path)?;
    identity(&file)
}

/// Closing the last handle contains the child if the service exits unexpectedly.
pub fn contain(child: &std::process::Child) -> io::Result<OwnedHandle> {
    let mut limits = JOBOBJECT_EXTENDED_LIMIT_INFORMATION::default();
    limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    // SAFETY: The job is anonymous and non-inheritable. All handles and limit data stay
    // alive across the calls. Assignment does not consume the child's process handle.
    unsafe {
        let raw = CreateJobObjectW(null(), null());
        if raw.is_null() {
            return Err(io::Error::last_os_error());
        }
        let job = OwnedHandle::from_raw_handle(raw);
        check(SetInformationJobObject(
            raw,
            JobObjectExtendedLimitInformation,
            (&limits as *const JOBOBJECT_EXTENDED_LIMIT_INFORMATION).cast(),
            size_of_val(&limits) as u32,
        ))?;
        check(AssignProcessToJobObject(raw, child.as_raw_handle()))?;
        Ok(job)
    }
}
