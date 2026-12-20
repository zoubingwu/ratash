//! Collects background-process and status subscription measurements.

use std::error::Error;
use std::io::{Read, Write};
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::thread;
use std::time::{Duration, Instant};

use serde_json::Value;

use ratash::signals::ShutdownSignal;

use super::CHILD_CLEANUP_TIMEOUT;
use super::process_support::ProcessChildGuard;
use super::reporting::{child_metric, resource_metric};
use super::runtime_support::{LifecycleGuard, curve_point};
use super::support::{elapsed_ms, ensure_collection_running, invalid};

pub(super) struct BackgroundProcessMetrics {
    pub(super) supervisor_idle_rss: f64,
    pub(super) service_idle_rss: f64,
    pub(super) combined_idle_rss: f64,
    pub(super) wakeups_per_second: f64,
    pub(super) supervisor_curve: Vec<Value>,
    pub(super) service_curve: Vec<Value>,
    pub(super) combined_curve: Vec<Value>,
}

pub(super) fn collect_background_process_metrics(
    resource_probe: &Path,
    supervisor_pid: u32,
    service_pid: u32,
    observation_seconds: u64,
    signal: &dyn ShutdownSignal,
) -> Result<BackgroundProcessMetrics, Box<dyn Error>> {
    let supervisor_pid = supervisor_pid.to_string();
    let service_pid = service_pid.to_string();
    let duration = observation_seconds.to_string();
    let wakeup_probe = ProcessChildGuard::new(
        Command::new(resource_probe)
            .args(["wakeups", &duration, &supervisor_pid, &service_pid])
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()?,
    );
    let started = Instant::now();
    let deadline = started + Duration::from_secs(observation_seconds);
    let supervisor_idle_rss =
        resource_metric(resource_probe, "rss", std::slice::from_ref(&supervisor_pid))?;
    let service_idle_rss =
        resource_metric(resource_probe, "rss", std::slice::from_ref(&service_pid))?;
    let combined_idle_rss = supervisor_idle_rss + service_idle_rss;
    let mut supervisor_curve = vec![curve_point(0, supervisor_idle_rss)];
    let mut service_curve = vec![curve_point(0, service_idle_rss)];
    let mut combined_curve = vec![curve_point(0, combined_idle_rss)];
    while Instant::now() < deadline {
        ensure_collection_running(signal)?;
        let supervisor_rss =
            resource_metric(resource_probe, "rss", std::slice::from_ref(&supervisor_pid))?;
        let service_rss =
            resource_metric(resource_probe, "rss", std::slice::from_ref(&service_pid))?;
        let elapsed = u64::try_from(started.elapsed().as_millis())?;
        supervisor_curve.push(curve_point(elapsed, supervisor_rss));
        service_curve.push(curve_point(elapsed, service_rss));
        combined_curve.push(curve_point(elapsed, supervisor_rss + service_rss));
        thread::sleep(
            Duration::from_secs(1).min(deadline.saturating_duration_since(Instant::now())),
        );
    }
    let wakeups_per_second = child_metric(wakeup_probe, "background wakeup probe", signal)?;
    Ok(BackgroundProcessMetrics {
        supervisor_idle_rss,
        service_idle_rss,
        combined_idle_rss,
        wakeups_per_second,
        supervisor_curve,
        service_curve,
        combined_curve,
    })
}

pub(super) struct ObserverProcessMetrics {
    pub(super) cold_start_ms: f64,
    pub(super) idle_rss: f64,
    pub(super) peak_memory: f64,
    pub(super) rss_curve: Vec<Value>,
}

pub(super) fn collect_observer_process_metrics(
    lifecycle: &LifecycleGuard,
    resource_probe: &Path,
    observation_seconds: u64,
    signal: &dyn ShutdownSignal,
) -> Result<ObserverProcessMetrics, Box<dyn Error>> {
    let socket = ratash::lifecycle::StatePaths::for_root(&lifecycle.state_root).ipc_socket;
    let start = Instant::now();
    let mut process = Command::new(std::env::current_exe()?)
        .arg("observe")
        .arg(socket)
        .stdout(Stdio::piped())
        .spawn()?;
    let mut stdout = process.stdout.take().expect("observer stdout is piped");
    let mut child = ProcessChildGuard::new(process);
    let pid = child.id()?.to_string();
    let (sender, receiver) = mpsc::sync_channel(1);
    let reader = thread::spawn(move || {
        let mut byte = [0];
        let _ = sender.send(stdout.read_exact(&mut byte).is_ok() && byte == [1]);
    });
    if !receiver
        .recv_timeout(Duration::from_secs(15))
        .unwrap_or(false)
    {
        return Err(invalid("status observer did not receive a snapshot"));
    }
    reader
        .join()
        .map_err(|_| invalid("status observer pipe failed"))?;
    let cold_start_ms = elapsed_ms(start);
    let idle_rss = resource_metric(resource_probe, "rss", std::slice::from_ref(&pid))?;
    let observation_start = Instant::now();
    let deadline = observation_start + Duration::from_secs(observation_seconds);
    let mut peak_memory = idle_rss;
    let mut rss_curve = vec![curve_point(0, idle_rss)];
    while Instant::now() < deadline {
        ensure_collection_running(signal)?;
        thread::sleep(
            Duration::from_secs(1).min(deadline.saturating_duration_since(Instant::now())),
        );
        let current = resource_metric(resource_probe, "rss", std::slice::from_ref(&pid))?;
        peak_memory = peak_memory.max(current);
        rss_curve.push(curve_point(
            u64::try_from(observation_start.elapsed().as_millis())?,
            current,
        ));
    }
    let status = child.terminate_and_reap_with_timeout(CHILD_CLEANUP_TIMEOUT)?;
    if status.is_none_or(|status| status.code().is_some()) {
        return Err(invalid("the status observer stopped before cleanup"));
    }
    Ok(ObserverProcessMetrics {
        cold_start_ms,
        idle_rss,
        peak_memory,
        rss_curve,
    })
}

// Measure the client side of the IPC boundary independently of GUI rendering.
pub(super) fn observe(socket: &Path) -> Result<(), Box<dyn Error>> {
    use ratash::ipc_runtime::{IpcClient, StatusStreamUpdate};
    let mut stream = IpcClient::new(socket.to_owned())
        .subscribe_status(None, 1)
        .map_err(|e| invalid(e.message))?;
    let mut ready = false;
    while let Some(update) = stream.next_item().map_err(|e| invalid(e.message))? {
        if matches!(update.item, StatusStreamUpdate::ResyncRequired { .. }) {
            return Err(invalid("status observer fell behind"));
        }
        if !ready {
            std::io::stdout().write_all(&[1])?;
            std::io::stdout().flush()?;
            ready = true;
        }
    }
    Err(invalid("status observer disconnected"))
}
