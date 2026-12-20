use std::io;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc::{self, SyncSender};
use std::sync::{Arc, Condvar, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

#[derive(Clone, Debug, Default)]
pub struct RuntimeWaker {
    inner: Arc<RuntimeWakeState>,
}

#[derive(Debug, Default)]
struct RuntimeWakeState {
    revision: Mutex<u64>,
    changed: Condvar,
}

impl RuntimeWaker {
    pub fn wake(&self) {
        let mut revision = self
            .inner
            .revision
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        *revision = revision.wrapping_add(1);
        self.inner.changed.notify_one();
    }
}

pub trait RuntimeWaiter {
    fn checkpoint(&self) -> u64;
    fn wait(&self, checkpoint: u64, timeout: Option<Duration>);
}

impl RuntimeWaiter for RuntimeWaker {
    fn checkpoint(&self) -> u64 {
        *self
            .inner
            .revision
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    fn wait(&self, checkpoint: u64, timeout: Option<Duration>) {
        let revision = self
            .inner
            .revision
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if *revision != checkpoint {
            return;
        }
        match timeout {
            Some(timeout) => {
                let _ = self
                    .inner
                    .changed
                    .wait_timeout_while(revision, timeout, |revision| *revision == checkpoint)
                    .unwrap_or_else(std::sync::PoisonError::into_inner);
            }
            None => {
                let _guard = self
                    .inner
                    .changed
                    .wait_while(revision, |revision| *revision == checkpoint)
                    .unwrap_or_else(std::sync::PoisonError::into_inner);
            }
        }
    }
}

pub trait RuntimeClock {
    fn now(&self) -> Duration;
}

#[derive(Debug)]
pub struct MonotonicClock {
    started_at: Instant,
}

impl Default for MonotonicClock {
    fn default() -> Self {
        Self {
            started_at: Instant::now(),
        }
    }
}

impl RuntimeClock for MonotonicClock {
    fn now(&self) -> Duration {
        self.started_at.elapsed()
    }
}

pub trait ShutdownSignal {
    fn shutdown_requested(&self) -> bool;

    fn install_waker(&self, _waker: RuntimeWaker) {}
}

pub struct ProcessSignalSource {
    requested: Arc<AtomicBool>,
    wake: Arc<Mutex<Option<RuntimeWaker>>>,
    stop_sender: Option<tokio::sync::oneshot::Sender<()>>,
    worker: Option<JoinHandle<()>>,
}

impl ProcessSignalSource {
    pub fn new() -> Result<Self, io::Error> {
        let requested = Arc::new(AtomicBool::new(false));
        let (stop_sender, stop_receiver) = tokio::sync::oneshot::channel();
        let (ready_sender, ready_receiver) = mpsc::sync_channel(1);
        let worker_requested = Arc::clone(&requested);
        let wake = Arc::new(Mutex::new(None));
        let worker_wake = Arc::clone(&wake);
        let worker = thread::Builder::new()
            .name("ratash-signals".to_owned())
            .spawn(move || {
                run_signal_worker(worker_requested, worker_wake, stop_receiver, ready_sender);
            })
            .map_err(|_| io::Error::other("The process signal listener could not start"))?;
        match ready_receiver.recv() {
            Ok(Ok(())) => Ok(Self {
                requested,
                wake,
                stop_sender: Some(stop_sender),
                worker: Some(worker),
            }),
            Ok(Err(error)) => {
                let _ = worker.join();
                Err(error)
            }
            Err(_) => {
                let _ = worker.join();
                Err(io::Error::other(
                    "The process signal listener stopped during startup",
                ))
            }
        }
    }
}

impl ShutdownSignal for ProcessSignalSource {
    fn shutdown_requested(&self) -> bool {
        self.requested.load(Ordering::Acquire)
    }

    fn install_waker(&self, waker: RuntimeWaker) {
        *self
            .wake
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner) = Some(waker);
    }
}

impl Drop for ProcessSignalSource {
    fn drop(&mut self) {
        if let Some(stop_sender) = self.stop_sender.take() {
            let _ = stop_sender.send(());
        }
        if let Some(worker) = self.worker.take() {
            let _ = worker.join();
        }
    }
}

#[cfg(unix)]
fn run_signal_worker(
    requested: Arc<AtomicBool>,
    wake: Arc<Mutex<Option<RuntimeWaker>>>,
    mut stop_receiver: tokio::sync::oneshot::Receiver<()>,
    ready_sender: SyncSender<Result<(), io::Error>>,
) {
    let runtime = match tokio::runtime::Builder::new_current_thread()
        .enable_io()
        .enable_time()
        .build()
    {
        Ok(runtime) => runtime,
        Err(_) => {
            let _ = ready_sender.send(Err(io::Error::other(
                "The process signal runtime could not start",
            )));
            return;
        }
    };
    runtime.block_on(async move {
        let mut interrupt =
            match tokio::signal::unix::signal(tokio::signal::unix::SignalKind::interrupt()) {
                Ok(signal) => signal,
                Err(_) => {
                    let _ = ready_sender.send(Err(io::Error::other(
                        "The interrupt signal listener could not start",
                    )));
                    return;
                }
            };
        let mut terminate =
            match tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()) {
                Ok(signal) => signal,
                Err(_) => {
                    let _ = ready_sender.send(Err(io::Error::other(
                        "The termination signal listener could not start",
                    )));
                    return;
                }
            };
        if ready_sender.send(Ok(())).is_err() {
            return;
        }
        tokio::select! {
            _ = interrupt.recv() => {
                requested.store(true, Ordering::Release);
                wake_runtime(&wake);
            }
            _ = terminate.recv() => {
                requested.store(true, Ordering::Release);
                wake_runtime(&wake);
            }
            _ = &mut stop_receiver => {}
        }
    });
}

#[cfg(not(unix))]
fn run_signal_worker(
    requested: Arc<AtomicBool>,
    wake: Arc<Mutex<Option<RuntimeWaker>>>,
    mut stop_receiver: tokio::sync::oneshot::Receiver<()>,
    ready_sender: SyncSender<Result<(), io::Error>>,
) {
    let runtime = match tokio::runtime::Builder::new_current_thread()
        .enable_io()
        .enable_time()
        .build()
    {
        Ok(runtime) => runtime,
        Err(_) => {
            let _ = ready_sender.send(Err(io::Error::other(
                "The process signal runtime could not start",
            )));
            return;
        }
    };
    let _ = ready_sender.send(Ok(()));
    runtime.block_on(async move {
        tokio::select! {
            result = tokio::signal::ctrl_c() => {
                if result.is_ok() {
                    requested.store(true, Ordering::Release);
                    wake_runtime(&wake);
                }
            }
            _ = &mut stop_receiver => {}
        }
    });
}

fn wake_runtime(wake: &Mutex<Option<RuntimeWaker>>) {
    if let Some(waker) = wake
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner)
        .as_ref()
    {
        waker.wake();
    }
}
