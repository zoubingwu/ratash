//! Standalone IPC contract fixture. ApplicationService rejects every mutation.
use ratash::application::{
    ApplicationService, LatencyFreshness, LatencyProbeStatus, LatencySummary, ProxyUpdate,
};
use ratash::domain::{NodeRecordId, ProbeGeneration};
use ratash::ipc_runtime::{IpcServer, IpcServerConfig, IpcStreamBroker, SameUserPeerAuthorizer};
use ratash::telemetry::{CoreLogRecord, LogLevel, LogSource};
use std::io::{self, Write};
use std::sync::Arc;
use std::time::{SystemTime, UNIX_EPOCH};

fn main() {
    let app = Arc::new(ApplicationService::new());
    let now = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap()
        .as_millis() as u64;
    let streams = Arc::new(IpcStreamBroker::new(1, now, app.status()).unwrap());
    streams
        .publish_log(CoreLogRecord::new(
            1,
            now,
            LogLevel::Info,
            LogSource::Stdout,
            "fixture",
        ))
        .unwrap();
    let _server = IpcServer::start_with_streams(
        &std::env::current_dir().unwrap().join("supervisor.sock"),
        Arc::clone(&app),
        Arc::new(SameUserPeerAuthorizer::current()),
        Arc::clone(&streams),
        IpcServerConfig::default(),
    )
    .unwrap();
    println!("ready");
    io::stdout().flush().unwrap();
    let mut command = String::new();
    io::stdin().read_line(&mut command).unwrap();
    if command.trim() == "probe" {
        let update = ProxyUpdate {
            snapshot_id: u64::MAX,
            probe_generation: ProbeGeneration(7),
            samples: vec![LatencySummary {
                node_id: NodeRecordId::for_core("Tokyo"),
                node_name: "Tokyo".to_owned(),
                delay_ms: Some(999),
                sampled_at_unix_ms: Some(now),
                freshness: LatencyFreshness::Fresh,
                probe_status: LatencyProbeStatus::Succeeded,
                probe_generation: ProbeGeneration(7),
            }],
        };
        streams
            .publish_status_with_proxies(2, now, app.status(), Some(update))
            .unwrap();
        streams.publish_status(3, now, app.status()).unwrap();
        io::stdin().read_line(&mut command).unwrap();
    }
}
