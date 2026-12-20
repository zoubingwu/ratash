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
        Arc::clone(&application),
        Arc::new(SameUserPeerAuthorizer::current()),
        Arc::clone(&streams),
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
    let mut update = application.status();
    update.supervisor.uptime_seconds = 42;
    streams.publish_status(2, 2, update).unwrap();
    assert!(status.next_item().unwrap().is_some());
    assert_eq!(status.resume_after_sequence(), Some(2));
    status.cancellation().cancel();
    assert!(status.next_item().unwrap().is_none());
    server
        .shutdown_until(Instant::now() + Duration::from_secs(3))
        .unwrap();
}

#[test]
fn privileged_policy_accepts_only_the_session_pipe() {
    use ratash::config::{AuthoritativeConfig, ConfigCompiler};
    use ratash::profile::{ProfileSnapshot, SnapshotLimits};

    let profile = ProfileSnapshot::parse(
        b"external-controller-pipe: untrusted\nexternal-controller-unix: /tmp/untrusted\nrules: ['MATCH,DIRECT']\n",
        SnapshotLimits::new(4096, 32),
    ).unwrap();
    let compiler = ConfigCompiler::bundled().unwrap();
    let endpoint = AuthoritativeConfig::new(r"\\.\pipe\ratash-core-fixture", "fixture");
    let candidate = compiler
        .compile(
            &profile,
            &["MATCH,DIRECT".into()],
            &endpoint,
            &std::env::temp_dir(),
        )
        .unwrap();
    assert!(!candidate.yaml().contains("untrusted"));
    assert!(!candidate.yaml().contains("external-controller-unix"));
    compiler
        .validate_privileged_candidate(candidate.yaml().as_bytes(), &endpoint, &Default::default())
        .unwrap();
    let other = AuthoritativeConfig::new(r"\\.\pipe\ratash-core-other", "fixture");
    assert!(
        compiler
            .validate_privileged_candidate(candidate.yaml().as_bytes(), &other, &Default::default())
            .is_err()
    );
}
