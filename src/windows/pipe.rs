//! Synchronous adapters over a shared completion port. Connection cancellation
//! wakes pending reads and writes without polling the GUI or the Supervisor.

use std::io::{self, Read, Write};
use std::net::Shutdown;
use std::path::{Path, PathBuf};
use std::sync::{
    Arc, OnceLock,
    atomic::{AtomicBool, Ordering},
};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use tokio::net::windows::named_pipe::{NamedPipeClient, NamedPipeServer};
use tokio::runtime::{Builder, Runtime};
use tokio::sync::{Notify, watch};

use crate::cancellation::CancellationToken;

fn runtime() -> &'static Runtime {
    static IO: OnceLock<Runtime> = OnceLock::new();
    IO.get_or_init(|| {
        Builder::new_multi_thread()
            .worker_threads(1)
            .enable_io()
            .enable_time()
            .thread_name("ratash-pipes")
            .build()
            .expect("Windows pipe runtime")
    })
}

pub(crate) fn deadline_after(timeout: Duration) -> io::Result<Instant> {
    Instant::now()
        .checked_add(timeout)
        .ok_or(io::ErrorKind::InvalidInput.into())
}

pub(crate) fn remaining_until(deadline: Instant) -> io::Result<Duration> {
    deadline
        .checked_duration_since(Instant::now())
        .filter(|t| !t.is_zero())
        .ok_or(io::ErrorKind::TimedOut.into())
}

fn user_pipe(path: &Path) -> PathBuf {
    let digest = crate::digest::sha256_hex(path.as_os_str().as_encoded_bytes());
    PathBuf::from(format!(r"\\.\pipe\ratash-{digest}"))
}

enum Endpoint {
    Client(NamedPipeClient),
    Server(NamedPipeServer),
}

#[derive(Clone)]
pub struct Pipe {
    endpoint: Arc<Endpoint>,
    cancel: watch::Sender<bool>,
    read_timeout: Arc<std::sync::Mutex<Duration>>,
    write_timeout: Arc<std::sync::Mutex<Duration>>,
}

impl Pipe {
    fn new(endpoint: Endpoint) -> Self {
        Self {
            endpoint: Arc::new(endpoint),
            cancel: watch::channel(false).0,
            read_timeout: Arc::new(std::sync::Mutex::new(crate::constants::IPC_REQUEST_TIMEOUT)),
            write_timeout: Arc::new(std::sync::Mutex::new(crate::constants::IPC_REQUEST_TIMEOUT)),
        }
    }

    pub(crate) fn connect_user(
        path: &Path,
        timeout: Duration,
        cancel: &CancellationToken,
    ) -> io::Result<Self> {
        let owner = ratash_windows::user_sid(std::process::id())?;
        Self::connect(&user_pipe(path), timeout, cancel, |pid| {
            Ok(ratash_windows::user_sid(pid)? == owner)
        })
    }

    pub(crate) fn connect(
        name: &Path,
        timeout: Duration,
        cancel: &CancellationToken,
        verify: impl FnOnce(u32) -> io::Result<bool>,
    ) -> io::Result<Self> {
        if !name
            .as_os_str()
            .to_string_lossy()
            .starts_with(r"\\.\pipe\ratash-")
        {
            return Err(io::ErrorKind::InvalidInput.into());
        }
        let _context = runtime().enter();
        let deadline = deadline_after(timeout)?;
        loop {
            if cancel.is_cancelled() {
                return Err(io::ErrorKind::Interrupted.into());
            }
            let remaining = remaining_until(deadline)?;
            match ratash_windows::connect(name) {
                Ok(pipe) => {
                    if !verify(ratash_windows::server_pid(&pipe)?)? {
                        return Err(io::ErrorKind::PermissionDenied.into());
                    }
                    return Ok(Self::new(Endpoint::Client(pipe)));
                }
                Err(e) if e.raw_os_error() == Some(231) => {
                    // ERROR_PIPE_BUSY means all listener instances are in use.
                    thread::sleep(remaining.min(Duration::from_millis(5)));
                }
                Err(e) => return Err(e),
            }
        }
    }

    pub(crate) fn try_clone(&self) -> io::Result<Self> {
        Ok(self.clone())
    }

    pub(crate) fn shutdown(&self, _: Shutdown) -> io::Result<()> {
        self.cancel.send_replace(true);
        Ok(())
    }

    pub(crate) fn set_read_timeout(&self, value: Option<Duration>) -> io::Result<()> {
        *self.read_timeout.lock().unwrap() = value.ok_or(io::ErrorKind::InvalidInput)?;
        Ok(())
    }
    pub(crate) fn set_write_timeout(&self, value: Option<Duration>) -> io::Result<()> {
        *self.write_timeout.lock().unwrap() = value.ok_or(io::ErrorKind::InvalidInput)?;
        Ok(())
    }

    async fn ready(&self, write: bool) -> io::Result<()> {
        match (self.endpoint.as_ref(), write) {
            (Endpoint::Client(c), true) => c.writable().await,
            (Endpoint::Client(c), false) => c.readable().await,
            (Endpoint::Server(s), true) => s.writable().await,
            (Endpoint::Server(s), false) => s.readable().await,
        }
    }

    fn wait(&self, deadline: Instant, write: bool, update: Option<&Notify>) -> io::Result<()> {
        let mut cancel = self.cancel.subscribe();
        if *cancel.borrow() {
            return Err(io::ErrorKind::ConnectionAborted.into());
        }
        runtime().block_on(async {
            tokio::select! {
                biased;
                _ = cancel.changed() => Err(io::ErrorKind::ConnectionAborted.into()),
                _ = tokio::time::sleep_until(deadline.into()) => Err(io::ErrorKind::TimedOut.into()),
                _ = async { if let Some(wake) = update { wake.notified().await; } }, if update.is_some() => Ok(()),
                result = self.ready(write) => {
                    result?;
                    // A readiness notification can outlive the request that caused it.
                    // Confirm a disconnect or an unexpected second request before closing.
                    if update.is_some() {
                        match self.try_read(&mut [0]) {
                            Err(err) if err.kind() == io::ErrorKind::WouldBlock => {}
                            Err(err) => return Err(err),
                            Ok(0) => return Err(io::ErrorKind::UnexpectedEof.into()),
                            Ok(_) => return Err(io::ErrorKind::InvalidData.into()),
                        }
                    }
                    Ok(())
                }
            }
        })
    }

    fn try_read(&self, bytes: &mut [u8]) -> io::Result<usize> {
        match self.endpoint.as_ref() {
            Endpoint::Server(p) => p.try_read(bytes),
            Endpoint::Client(p) => p.try_read(bytes),
        }
    }

    fn transfer(
        &self,
        write: bool,
        mut operation: impl FnMut(&Endpoint) -> io::Result<usize>,
    ) -> io::Result<usize> {
        let timeout = if write {
            &self.write_timeout
        } else {
            &self.read_timeout
        };
        let deadline = deadline_after(*timeout.lock().unwrap())?;
        loop {
            if *self.cancel.borrow() {
                return Err(io::ErrorKind::ConnectionAborted.into());
            }
            match operation(&self.endpoint) {
                Err(e) if e.kind() == io::ErrorKind::WouldBlock => {
                    self.wait(deadline, write, None)?
                }
                result => return result,
            }
        }
    }
}

impl Read for Pipe {
    fn read(&mut self, bytes: &mut [u8]) -> io::Result<usize> {
        self.transfer(false, |_| self.try_read(bytes))
    }
}

impl Write for Pipe {
    fn write(&mut self, bytes: &[u8]) -> io::Result<usize> {
        self.transfer(true, |pipe| match pipe {
            Endpoint::Server(p) => p.try_write(bytes),
            Endpoint::Client(p) => p.try_write(bytes),
        })
    }
    fn flush(&mut self) -> io::Result<()> {
        let timeout = *self.write_timeout.lock().unwrap();
        self.wait(deadline_after(timeout)?, true, None)
    }
}

#[derive(Clone, Default, Debug)]
pub(crate) struct Waker(Arc<Notify>);

impl Waker {
    pub fn wake(&self) -> io::Result<()> {
        self.0.notify_one();
        Ok(())
    }
}

pub(crate) struct DeadlineUnixStream {
    pipe: Pipe,
    timeout: Duration,
    deadline: Instant,
    wake: Waker,
}

impl DeadlineUnixStream {
    pub fn new(pipe: Pipe, timeout: Duration) -> io::Result<Self> {
        Ok(Self {
            pipe,
            timeout,
            deadline: deadline_after(timeout)?,
            wake: Waker::default(),
        })
    }
    pub fn begin_read(&mut self) -> io::Result<()> {
        self.begin_read_until(deadline_after(self.timeout)?)
    }
    pub fn begin_write(&mut self) -> io::Result<()> {
        self.begin_write_until(deadline_after(self.timeout)?)
    }
    pub fn begin_read_until(&mut self, deadline: Instant) -> io::Result<()> {
        remaining_until(deadline)?;
        self.deadline = deadline;
        Ok(())
    }
    pub fn begin_write_until(&mut self, deadline: Instant) -> io::Result<()> {
        self.begin_read_until(deadline)
    }
    pub fn update_waker(&self) -> io::Result<Waker> {
        Ok(self.wake.clone())
    }
    pub fn wait_for_update(&mut self, deadline: Instant) -> io::Result<()> {
        self.pipe.wait(deadline, false, Some(&self.wake.0))
    }
}

impl Read for DeadlineUnixStream {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        self.pipe
            .set_read_timeout(Some(remaining_until(self.deadline)?))?;
        self.pipe.read(buf)
    }
}

impl Write for DeadlineUnixStream {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.pipe
            .set_write_timeout(Some(remaining_until(self.deadline)?))?;
        self.pipe.write(buf)
    }
    fn flush(&mut self) -> io::Result<()> {
        self.pipe.flush()
    }
}

pub(crate) struct Listener {
    shutdown: Arc<AtomicBool>,
    stop: tokio::sync::oneshot::Sender<()>,
    worker: JoinHandle<io::Result<()>>,
}

impl Listener {
    pub(crate) fn user(
        path: &Path,
        limit: usize,
        handler: impl Fn(Pipe, &AtomicBool) + Send + Sync + 'static,
    ) -> io::Result<Self> {
        let sid = ratash_windows::user_sid(std::process::id())?;
        Self::start(user_pipe(path), &sid, limit, move |pipe, _, stop| {
            handler(pipe, stop)
        })
    }

    pub(crate) fn start(
        name: PathBuf,
        user: &str,
        limit: usize,
        handler: impl Fn(Pipe, u32, &AtomicBool) + Send + Sync + 'static,
    ) -> io::Result<Self> {
        if limit == 0 {
            return Err(io::ErrorKind::InvalidInput.into());
        }
        let _context = runtime().enter();
        let security =
            ratash_windows::pipe_security(&ratash_windows::user_sid(std::process::id())?, user)?;
        let mut listener = ratash_windows::listen(&name, &security, true)?;
        let user = user.to_owned();
        let (stop, mut stopped) = tokio::sync::oneshot::channel();
        let shutdown = Arc::new(AtomicBool::new(false));
        let flag = shutdown.clone();
        let handler = Arc::new(handler);
        let worker = thread::Builder::new()
            .name("ratash-pipe-listener".into())
            .spawn(move || {
                let mut workers: Vec<(watch::Sender<bool>, JoinHandle<()>)> = Vec::new();
                let result = runtime().block_on(async {
                    loop {
                        tokio::select! {
                            _ = &mut stopped => break Ok(()),
                            connected = listener.connect() => connected?,
                        }
                        let next = ratash_windows::listen(&name, &security, false)?;
                        let client = std::mem::replace(&mut listener, next);
                        workers.retain(|(_, worker)| !worker.is_finished());
                        if workers.len() >= limit {
                            continue;
                        }
                        let Ok(pid) = ratash_windows::client_pid(&client) else {
                            continue;
                        };
                        if ratash_windows::user_sid(pid).as_deref().ok() != Some(&user) {
                            continue;
                        }
                        let pipe = Pipe::new(Endpoint::Server(client));
                        let handler = handler.clone();
                        let flag = flag.clone();
                        let cancel = pipe.cancel.clone();
                        let worker = thread::Builder::new()
                            .name("ratash-pipe-request".into())
                            .spawn(move || handler(pipe, pid, &flag))?;
                        workers.push((cancel, worker));
                    }
                });
                flag.store(true, Ordering::Release);
                for (cancel, _) in &workers {
                    cancel.send_replace(true);
                }
                for (_, worker) in workers {
                    let _ = worker.join();
                }
                result
            })?;
        Ok(Self {
            shutdown,
            stop,
            worker,
        })
    }

    pub(crate) fn shutdown(self, deadline: Instant) -> io::Result<()> {
        self.shutdown.store(true, Ordering::Release);
        let _ = self.stop.send(());
        while !self.worker.is_finished() {
            thread::sleep(remaining_until(deadline)?.min(Duration::from_millis(5)));
        }
        self.worker
            .join()
            .map_err(|_| io::Error::other("Windows pipe listener failed"))?
    }
}

impl std::fmt::Debug for Pipe {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("Pipe")
    }
}
