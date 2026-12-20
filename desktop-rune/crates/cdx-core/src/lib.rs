//! `cdx-core` — the "server" side of CDX desktop: owns state, talks to `codex app-server`
//! (out of process, JSON-RPC over stdio) and answers the UI through [`cdx_contract::CoreHandle`].
//!
//! For the UI-first milestone this crate ships [`mock::MockCore`]: a fully in-memory core
//! driven by fixtures, implementing the very same `CoreHandle` the real core will implement.

#![forbid(unsafe_code)]

pub mod fixtures;
pub mod mock;

pub use mock::MockCore;
