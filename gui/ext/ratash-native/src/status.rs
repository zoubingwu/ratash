use std::sync::{LazyLock, Mutex, MutexGuard};

use nsh_core::prelude::JsObject;
use ratash::cancellation::CancellationToken;
use ratash::domain::{
    ConnectionRecord, CoreLifecycle, SampleState, StatusSnapshot, StreamState, TunReason,
};
use ratash::ipc_runtime::{IpcClient, StatusStream, StatusStreamUpdate};

use super::{CANCELLED, message};

#[derive(JsObject)]
pub struct Overview {
    sampled_at: u64,
    session: String,
    supervisor: String,
    core: String,
    tun: bool,
    reason: Option<String>,
    generation: String,
    profile_id: String,
    profile: String,
    group: String,
    node_id: String,
    node: String,
    latency: Option<u64>,
    upload: u64,
    download: u64,
    traffic_live: bool,
    connections_live: bool,
    logs_live: bool,
    count: u64,
    has_probes: bool,
    testing: u64,
    overdue: u64,
    applying: bool,
    recovery: String,
    health: Vec<String>,
}

#[derive(JsObject)]
pub struct Connection {
    id: String,
    destination: String,
    address: String,
    network: String,
    rule: String,
    chain: String,
    upload: u64,
    download: u64,
}

impl From<ConnectionRecord> for Connection {
    fn from(row: ConnectionRecord) -> Self {
        let ip = row.destination_ip.unwrap_or_default();
        let destination = row
            .host
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| ip.clone());
        let address = match row.destination_port {
            Some(port) if ip.contains(':') => format!("[{ip}]:{port}"),
            Some(port) if !ip.is_empty() => format!("{ip}:{port}"),
            Some(port) => format!("Port {port}"),
            None => ip,
        };
        Self {
            id: row.id,
            destination,
            address,
            network: row.network,
            rule: row
                .rule_payload
                .filter(|s| !s.is_empty())
                .map_or_else(|| row.rule.clone(), |p| format!("{} · {p}", row.rule)),
            chain: row.chains.into_iter().rev().collect::<Vec<_>>().join(" → "),
            upload: row.upload_bytes,
            download: row.download_bytes,
        }
    }
}

#[derive(Default)]
pub struct Watch {
    epoch: u32,
    details: bool,
    token: CancellationToken,
    stream: Option<StatusStream>,
    rows: Vec<ConnectionRecord>,
}

static WATCH: LazyLock<Mutex<Watch>> = LazyLock::new(Default::default);

fn watch() -> MutexGuard<'static, Watch> {
    WATCH
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner)
}

impl Watch {
    pub fn reset(details: bool) -> u32 {
        let mut w = watch();
        let epoch = w.epoch.wrapping_add(1);
        let mut previous = std::mem::replace(
            &mut *w,
            Self {
                epoch,
                details,
                ..Default::default()
            },
        );
        // Searches during a retry still use the last displayed connections.
        // Leaving the detail view releases them immediately.
        if details {
            w.rows = std::mem::take(&mut previous.rows);
        }
        drop(w);
        previous.token.cancel();
        epoch
    }

    // Take the stream out for the wait. Switching pages can still interrupt it.
    pub fn next(epoch: u32, ipc: &IpcClient) -> Result<Overview, String> {
        let (stream, details, token) = {
            let mut w = watch();
            if w.epoch != epoch {
                return Err(CANCELLED.into());
            }
            (w.stream.take(), w.details, w.token.clone())
        };
        let mut stream = match stream {
            Some(s) => s,
            None if details => ipc
                .subscribe_status_cancellable(None, epoch.into(), &token)
                .map_err(message)?,
            None => ipc
                .subscribe_summary(epoch.into(), &token)
                .map_err(message)?,
        };
        let cancel = stream.cancellation();
        let _interrupt = token.register_interrupt(move || cancel.cancel());
        let (timestamp, mut snapshot) = match stream.next_item().map_err(message)?.map(|i| i.item) {
            Some(
                StatusStreamUpdate::Snapshot {
                    timestamp_unix_ms,
                    snapshot,
                    ..
                }
                | StatusStreamUpdate::Delta {
                    timestamp_unix_ms,
                    snapshot,
                    ..
                },
            ) => (timestamp_unix_ms, snapshot),
            _ => return Err("Lost contact with the Supervisor.".into()),
        };
        let mut w = watch();
        if w.epoch != epoch {
            return Err(CANCELLED.into());
        }
        w.rows = std::mem::take(&mut snapshot.connections);
        w.stream = Some(stream);
        drop(w);
        Ok(Overview::new(snapshot, timestamp))
    }

    pub fn connections(query: &str) -> Vec<Connection> {
        let needle = query.trim().to_lowercase();
        let rows = watch().rows.clone();
        rows.into_iter()
            .map(Connection::from)
            .filter(|row| {
                needle.is_empty()
                    || [
                        &row.destination,
                        &row.address,
                        &row.rule,
                        &row.chain,
                        &row.network,
                    ]
                    .iter()
                    .any(|s| s.to_lowercase().contains(&needle))
            })
            .collect()
    }
}

impl Overview {
    fn new(s: StatusSnapshot, sampled_at: u64) -> Self {
        let (profile_id, profile) = s
            .active_profile
            .map(|p| (p.id.to_string(), p.name))
            .unwrap_or_default();
        let (node_id, node) = s
            .selected_node
            .map(|n| (n.id.as_str().to_owned(), n.name))
            .unwrap_or_default();
        let tun = s.core.lifecycle == CoreLifecycle::Ready && s.tun.effective;
        let reason = s.tun.reason.map(|r| {
            match r {
                TunReason::NoActiveProfile => "Add a subscription to connect.",
                TunReason::PermissionDenied => {
                    "Network access was denied. Check the installed Ratash service."
                }
                TunReason::Unsupported => "This system does not support network capture.",
                TunReason::CoreUnavailable => "The Mihomo Core is unavailable.",
            }
            .to_owned()
        });
        let traffic_live = tun
            && s.traffic.state == SampleState::Fresh
            && s.stream_health.traffic == StreamState::Healthy;
        Self {
            sampled_at,
            session: s.supervisor.started_at_unix_ms.to_string(),
            supervisor: format!("{:?}", s.supervisor.lifecycle),
            core: format!("{:?}", s.core.lifecycle),
            tun,
            reason,
            generation: s
                .runtime_generation
                .map(|v| v.0.to_string())
                .unwrap_or_default(),
            profile_id,
            profile,
            node_id,
            node,
            group: s.primary_proxy_group.unwrap_or_default(),
            latency: s
                .latency
                .filter(|l| l.state == SampleState::Fresh)
                .and_then(|l| l.delay_ms),
            upload: s.traffic.upload_bytes_per_second,
            download: s.traffic.download_bytes_per_second,
            traffic_live,
            connections_live: s.stream_health.connections == StreamState::Healthy,
            logs_live: s.stream_health.logs == StreamState::Healthy,
            count: s.connection_count,
            has_probes: s.probe_queue.active_node_count > 0,
            testing: s.probe_queue.in_flight_count,
            overdue: s.probe_queue.stale_node_count,
            applying: matches!(
                s.apply_state,
                ratash::domain::ApplyState::Applying | ratash::domain::ApplyState::Recovering
            ),
            recovery: format!("{:?}", s.runtime_apply.recovery.status),
            health: s
                .supervisor
                .health_reasons
                .into_iter()
                .map(|r| format!("{r:?}"))
                .collect(),
        }
    }
}
