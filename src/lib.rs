#![forbid(unsafe_code)]

pub mod application;
pub mod background;
pub mod cancellation;
pub mod cli;
pub mod config;
pub mod constants;
pub mod contract;
pub mod core;
#[cfg(unix)]
pub mod core_guardian;
pub mod core_service_ipc;
pub mod daemon;
pub mod diagnostics;
mod digest;
pub mod domain;
pub mod error;
pub mod frontend_ipc;
pub mod geodata;
mod installed_asset;
pub mod ipc;
pub mod ipc_runtime;
pub mod lifecycle;
pub mod mihomo;
mod mihomo_command;
pub mod persistence;
mod platform_fs;
pub mod process_controller;
pub mod production;
pub mod profile;
pub mod profile_source;
pub mod rule;
pub mod runtime_adapters;
pub mod runtime_bundle;
pub mod scheduler;
pub mod service;
pub mod shutdown_ipc;
pub mod signals;
pub mod state;
pub mod supervisor;
pub mod telemetry;
pub mod transaction;
#[cfg(unix)]
mod unix_io;
pub mod validator;

#[cfg(windows)]
mod windows;
#[cfg(windows)]
use windows::pipe as unix_io;
