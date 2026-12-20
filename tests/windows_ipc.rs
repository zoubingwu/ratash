#![cfg(windows)]

use std::sync::Arc;
use std::time::{Duration, Instant};

use ratash::application::{
    ApplicationClient, ApplicationOperation, ApplicationOutput, ApplicationService,
};
use ratash::cancellation::CancellationToken;
use ratash::ipc_runtime::{
    IpcClient, IpcServer, IpcServerConfig, IpcStreamBroker, SameUserPeerAuthorizer,
};

#[test]
fn desktop_pipe_supports_requests_and_interruptible_status_subscriptions() {
    let path = std::env::temp_dir().join(uuid::Uuid::new_v4().to_string());
    let application = Arc::new(ApplicationService::new());
    let streams = Arc::new(IpcStreamBroker::new(1, 1, application.status()).unwrap());
    let mut server = IpcServer::start_with_streams(
        &path,
        application,
        Arc::new(SameUserPeerAuthorizer::current()),
        streams,
        IpcServerConfig::default(),
    )
    .unwrap();
    let client = IpcClient::new(&path);
    let reply = client.execute(ApplicationOperation::GetStatus).unwrap();
    assert!(matches!(reply, ApplicationOutput::Status(_)));
    let mut status = client
        .subscribe_summary(1, &CancellationToken::default())
        .unwrap();
    assert!(status.next_item().unwrap().is_some());
    status.cancellation().cancel();
    assert!(status.next_item().unwrap().is_none());
    server
        .shutdown_until(Instant::now() + Duration::from_secs(3))
        .unwrap();
}
