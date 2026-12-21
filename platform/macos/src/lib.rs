//! The macOS allocator boundary for long-lived Ratash processes.

#![cfg(target_os = "macos")]

use std::ffi::c_void;

unsafe extern "C" {
    fn malloc_zone_pressure_relief(zone: *mut c_void, goal: usize) -> usize;
}

/// Return free pages after a burst of configuration parsing and staging.
pub fn release_unused_memory() {
    // SAFETY: libSystem accepts a null zone to examine all malloc zones and
    // zero to release as much unused memory as possible. It owns the zones.
    unsafe { malloc_zone_pressure_relief(std::ptr::null_mut(), 0) };
}
