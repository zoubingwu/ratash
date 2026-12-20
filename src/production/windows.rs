//! Windows Service Control Manager entry. Paths are fixed by the machine-wide
//! installation. No caller-supplied executable or state path is accepted.
use std::ffi::OsString;
use std::sync::mpsc;

use windows_service::{
    define_windows_service,
    service::{
        ServiceControl, ServiceControlAccept, ServiceExitCode, ServiceState, ServiceStatus,
        ServiceType,
    },
    service_control_handler::{self, ServiceControlHandlerResult, ServiceStatusHandle},
    service_dispatcher,
};

use super::*;
use crate::windows::{DESKTOP_OWNER, SERVICE_NAME};

pub struct CoreServiceInvocation;

impl CoreServiceInvocation {
    pub fn parse_process_arguments(args: &[OsString]) -> io::Result<Option<Self>> {
        if args.get(1).and_then(|s| s.to_str()) != Some(INTERNAL_CORE_SERVICE_MODE) {
            return Ok(None);
        }
        if args.len() != 2 {
            return Err(io::ErrorKind::InvalidInput.into());
        }
        Ok(Some(Self))
    }
}

define_windows_service!(service_entry, service_main);

pub fn run_core_service(_: CoreServiceInvocation) -> io::Result<()> {
    service_dispatcher::start(SERVICE_NAME, service_entry).map_err(io::Error::other)
}

fn report(handle: &ServiceStatusHandle, state: ServiceState, code: u32) -> io::Result<()> {
    let pending = matches!(
        state,
        ServiceState::StartPending | ServiceState::StopPending
    );
    handle
        .set_service_status(ServiceStatus {
            service_type: ServiceType::OWN_PROCESS,
            current_state: state,
            controls_accepted: if state == ServiceState::Running {
                ServiceControlAccept::STOP | ServiceControlAccept::SHUTDOWN
            } else {
                ServiceControlAccept::empty()
            },
            exit_code: ServiceExitCode::Win32(code),
            checkpoint: u32::from(pending),
            wait_hint: if pending {
                Duration::from_secs(30)
            } else {
                Duration::ZERO
            },
            process_id: None,
        })
        .map_err(io::Error::other)
}

fn service_main(_: Vec<OsString>) {
    let (stop, stopped) = mpsc::sync_channel(1);
    let Ok(handle) = service_control_handler::register(SERVICE_NAME, move |event| match event {
        ServiceControl::Interrogate => ServiceControlHandlerResult::NoError,
        ServiceControl::Stop | ServiceControl::Shutdown => {
            let _ = stop.try_send(());
            ServiceControlHandlerResult::NoError
        }
        _ => ServiceControlHandlerResult::NotImplemented,
    }) else {
        return;
    };
    let result = run(&handle, stopped);
    let _ = report(&handle, ServiceState::Stopped, u32::from(result.is_err()));
}

fn run(handle: &ServiceStatusHandle, stopped: mpsc::Receiver<()>) -> io::Result<()> {
    report(handle, ServiceState::StartPending, 0)?;
    let sid = crate::windows::owner_sid()?;
    let root = PathBuf::from(r"C:\Program Files\Ratash\service\runtime");
    let compiler = ConfigCompiler::bundled().map_err(invalid_product_configuration)?;
    let (_, binary_digest) = verified_binary(Path::new(BUNDLED_MIHOMO_PATH))?;
    let runtime = Arc::new(
        PrivilegedCoreRuntimeService::new(
            PrivilegedServiceConfig::product_defaults(
                root.clone(),
                compiler.compiler_policy_sha256().to_owned(),
                binary_digest,
            ),
            PrivilegedServiceDependencies {
                credentials: Box::new(ExactCallerCredentials {
                    owner_uid: DESKTOP_OWNER,
                }),
                identities: Box::new(SystemProcessIdentityProbe),
                tun: Box::new(crate::process_controller::SystemTunCapabilityPreflight),
                configuration_policy: Box::new(BundledConfigurationPolicy { compiler }),
                secrets: Box::new(UuidSecretGenerator),
                processes: Box::new(NativeCoreProcessController::product_defaults()?),
            },
        )
        .map_err(invalid_product_configuration)?,
    );
    let listener = crate::core_service_ipc::listen_windows(root, runtime.clone(), &sid)?;
    report(handle, ServiceState::Running, 0)?;
    let clock = MonotonicClock::default();
    loop {
        let now = clock.now();
        let delay = runtime
            .maintenance_step(now)
            .map(|step| {
                step.next_deadline
                    .saturating_sub(now)
                    .min(CORE_SERVICE_LIVENESS_INTERVAL)
            })
            .unwrap_or(CORE_SERVICE_LIVENESS_INTERVAL);
        match stopped.recv_timeout(delay) {
            Err(mpsc::RecvTimeoutError::Timeout) => {}
            _ => break,
        }
    }
    let _ = report(handle, ServiceState::StopPending, 0);
    let result = listener.shutdown(Instant::now() + DAEMON_SHUTDOWN_TIMEOUT);
    runtime.shutdown_service().map_err(io::Error::other)?;
    result
}
