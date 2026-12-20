//! Privileged CoreRuntime IPC client and server adapters.

mod authorization;
mod client;
mod error;
#[cfg(unix)]
mod ingress;
mod server;
#[cfg(unix)]
mod socket;
#[cfg(windows)]
mod transfer;
mod wire;

pub use authorization::{CoreServicePeerAuthorizer, CoreServicePeerIdentity};
pub use client::CoreServiceClient;
#[cfg(windows)]
pub(crate) use server::listen_windows;
#[cfg(unix)]
pub use server::{CoreServiceServer, CoreServiceServerConfig};

pub const CORE_SERVICE_IPC_PROTOCOL_VERSION: u16 = 1;
