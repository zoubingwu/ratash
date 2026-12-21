//! Standalone IPC contract fixture. ApplicationService rejects every mutation.
use ratash::application::ApplicationService;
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
        app,
        Arc::new(SameUserPeerAuthorizer::current()),
        streams,
        IpcServerConfig::default(),
    )
    .unwrap();
    println!("ready");
    io::stdout().flush().unwrap();
    io::stdin().read_line(&mut String::new()).unwrap();
}
