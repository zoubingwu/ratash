#![forbid(unsafe_code)]

//! The desktop is an unprivileged client of the installed Supervisor.
mod catalog;
mod status;
mod update;

use std::sync::{Arc, LazyLock, Mutex, OnceLock};

use nsh_core::prelude::*;
use ratash::application::{
    ApplicationClient, ApplicationError, ApplicationErrorDetails, ApplicationOperation as Op,
    ApplicationOutput as Output, RecoveryStatus, RulePlacement,
};
use ratash::cancellation::CancellationToken;
use ratash::constants::RULE_STRING_MAX_BYTES;
use ratash::domain::{RuntimeGeneration, SubscriptionUrl};
use ratash::error::ErrorCode;
use ratash::ipc_runtime::IpcClient;
use ratash::production::ProductionApplicationClient;
use ratash::rule::{RuleString, parse_rule};

use catalog::{Catalog, NodeFilter, NodePage, RulePage};
use status::{Connection, Overview, Watch};
use update::UpdateInfo;

#[native_module("ratash-native")]
fn native(registry: &mut Registry) {
    // Keep room for the flag atlas and a few decoded panoramas during transitions.
    nsh_core::image::budget().set_limit(6 << 20);
    registry.module::<Ratash>();
}

const CANCELLED: &str = "The view has changed.";
const UNEXPECTED: &str =
    "Unexpected reply from Ratash. Check that the app and service are up to date.";

fn client() -> Result<&'static ProductionApplicationClient, String> {
    static CLIENT: OnceLock<Result<ProductionApplicationClient, String>> = OnceLock::new();
    CLIENT
        .get_or_init(|| ProductionApplicationClient::installed().map_err(message))
        .as_ref()
        .map_err(Clone::clone)
}

fn ipc() -> Result<Arc<IpcClient>, String> {
    client().map(ProductionApplicationClient::ipc)
}

fn message(error: ApplicationError) -> String {
    let mut text = error.message;
    if let Some(ApplicationErrorDetails::RuntimeApplyFailure(details)) = error.details {
        let recovery = match details.recovery.status {
            RecoveryStatus::Succeeded => "The previous configuration was restored.",
            RecoveryStatus::Pending => "Recovery is still in progress.",
            RecoveryStatus::Failed => "Recovery failed. Check the Core status before retrying.",
            RecoveryStatus::NotRequired => "The saved configuration is unchanged.",
        };
        text.push(' ');
        text.push_str(recovery);
    }
    text
}

async fn worker<T: Send + 'static>(
    work: impl FnOnce() -> Result<T, String> + Send + 'static,
) -> Result<T, String> {
    blocking(work)
        .await
        .map_err(|_| "The background request was interrupted.".to_owned())?
}

/// A single window owns one list cache. Closing it cancels reads, never writes.
#[derive(Default)]
struct Details {
    cancel: CancellationToken,
    catalog: Catalog,
}

static DETAILS: LazyLock<Mutex<Arc<Details>>> = LazyLock::new(Default::default);

fn details() -> Arc<Details> {
    DETAILS
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner)
        .clone()
}

impl Details {
    fn read(&self, op: Op) -> Result<Output, String> {
        ipc()?
            .execute_cancellable(op, &self.cancel)
            .map_err(message)
    }
}

#[derive(JsObject)]
#[prop(tag = "kind", exact)]
pub enum Action {
    Start,
    Restart,
    Stop,
    AddProfile {
        url: String,
    },
    UseProfile {
        id: String,
    },
    RefreshProfile {
        id: String,
    },
    RemoveProfile {
        id: String,
    },
    Select {
        generation: String,
        group: String,
        node: String,
    },
    Probe {
        generation: String,
        node: Option<String>,
    },
    AddRule {
        generation: String,
        rule: String,
        before: Option<String>,
    },
    ReplaceRule {
        generation: String,
        previous: String,
        rule: String,
    },
    RemoveRule {
        generation: String,
        rule: String,
    },
}

fn generation(value: &str) -> Result<RuntimeGeneration, String> {
    value
        .parse::<u64>()
        .map(RuntimeGeneration)
        .map_err(|_| CANCELLED.to_owned())
}

impl Action {
    fn operation(self) -> Result<Op, String> {
        Ok(match self {
            Self::Start => Op::Start,
            Self::Restart => Op::Restart,
            Self::Stop => Op::Stop,
            Self::AddProfile { url } => Op::ProfileAdd {
                subscription_url: SubscriptionUrl::parse(url.trim())
                    .map_err(|_| "Enter a valid HTTP or HTTPS subscription URL.")?,
            },
            Self::UseProfile { id } => Op::ProfileUse { profile: id },
            Self::RefreshProfile { id } => Op::ProfileRefresh { profile: id },
            Self::RemoveProfile { id } => Op::ProfileRemove { profile: id },
            Self::Select {
                generation: rev,
                group,
                node,
            } => Op::ProxySelect {
                expected_generation: Some(generation(&rev)?),
                group,
                node,
            },
            Self::Probe {
                generation: rev,
                node,
            } => Op::DelayProbe {
                expected_generation: generation(&rev)?,
                node,
            },
            Self::AddRule {
                generation: rev,
                rule,
                before,
            } => Op::RuleAdd {
                expected_generation: Some(generation(&rev)?),
                rule,
                placement: before.map_or(RulePlacement::Append, RulePlacement::Before),
            },
            Self::ReplaceRule {
                generation: rev,
                previous,
                rule,
            } => Op::RuleReplace {
                expected_generation: Some(generation(&rev)?),
                old_rule: previous,
                new_rule: rule,
            },
            Self::RemoveRule {
                generation: rev,
                rule,
            } => Op::RuleRemove {
                expected_generation: Some(generation(&rev)?),
                rule,
            },
        })
    }
}

#[derive(JsObject)]
pub struct Profile {
    id: String,
    name: String,
    url: String,
    active: bool,
    updated: u64,
    next: u64,
    error: Option<String>,
}

#[derive(JsObject)]
pub struct LogLine {
    id: String,
    time: u64,
    level: String,
    source: String,
    message: String,
}

#[derive(JsObject)]
pub struct LogBatch {
    rows: Vec<LogLine>,
    cursor: Option<String>,
    dropped: u64,
    gap: bool,
}

/// Typed foreground operations over the user's private IPC socket.
#[module]
pub struct Ratash;

#[module]
impl Ratash {
    /// Refresh routing databases without restarting the current connection.
    pub async fn refresh_geo_data() -> Result<bool, String> {
        worker(|| {
            ratash::production::refresh_installed_geo_data()
                .map_err(|_| "Could not update Geo data. Try again later.".to_string())
        })
        .await
    }

    /// Find a newer stable release compatible with this installation.
    pub async fn check_update(current: String) -> Result<Option<UpdateInfo>, String> {
        worker(move || update::check(&current)).await
    }

    /// Cache and verify the selected full installer without running it.
    pub async fn download_update() -> Result<(), String> {
        worker(update::download).await
    }

    /// Report the current full download percentage.
    pub fn update_progress() -> u32 {
        update::progress()
    }

    /// Hand a verified installation to the user-authorized restart helper.
    pub async fn install_update(reconnect: bool) -> Result<(), String> {
        worker(move || update::install(reconnect)).await
    }

    /// Distinguish first launch from a stopped, configured Supervisor.
    pub async fn has_configuration() -> Result<bool, String> {
        worker(|| {
            let paths = ratash::lifecycle::StatePaths::discover()
                .map_err(|_| "Could not locate Ratash state.")?;
            ratash::persistence::PersistenceStore::has_manifest(&paths.persistence)
                .map_err(|_| "Could not check Ratash state.".to_owned())
        })
        .await
    }

    /// Start a new status subscription, interrupting the previous read.
    pub fn watch(connections: bool) -> u32 {
        Watch::reset(connections)
    }

    /// Return null only when the Supervisor has stopped. Stream errors are retryable.
    pub async fn next_status(subscription: u32) -> Result<Option<Overview>, String> {
        worker(move || {
            let client = client()?;
            match Watch::next(subscription, &client.ipc()) {
                Ok(status) => Ok(Some(status)),
                Err(_) if client.supervisor_stopped() => Ok(None),
                Err(error) => Err(error),
            }
        })
        .await
    }

    /// Interrupt page reads. Only a visible window may keep its last Node catalog.
    pub fn clear(keep_nodes: bool) {
        let mut active = DETAILS
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        let mut next = Details::default();
        if keep_nodes {
            next.catalog = active.catalog.retain_nodes();
        }
        let previous = std::mem::replace(&mut *active, Arc::new(next));
        drop(active);
        previous.cancel.cancel();
    }

    /// Release unleased images and idle heap pages after navigation or window close.
    pub async fn release_window_caches() {
        let _ = blocking(|| {
            nsh_core::image::loader::loader().clear();
            nsh_core::image::budget().clear();
        })
        .await;
    }

    /// Return only after the Supervisor has acknowledged the action.
    pub async fn run(action: Action) -> Result<(), String> {
        static WRITE: Mutex<()> = Mutex::new(());
        worker(move || {
            let _guard = WRITE
                .try_lock()
                .map_err(|_| "Another operation is still in progress.")?;
            let client = client()?;
            let operation = action.operation()?;
            // A read can briefly hold the state lock. Only RuleBusy guarantees that
            // the guarded mutation never started. Never replay an uncertain write.
            let mut result = client.execute(operation.clone());
            for delay in [25, 75, 150] {
                if !matches!(&result, Err(e) if e.code == ErrorCode::RuleBusy) {
                    break;
                }
                std::thread::sleep(std::time::Duration::from_millis(delay));
                result = client.execute(operation.clone());
            }
            result.map(|_| ()).map_err(message)
        })
        .await
    }

    /// List subscriptions with credentials removed before entering JavaScript.
    pub async fn profiles() -> Result<Vec<Profile>, String> {
        let page = details();
        worker(move || {
            let Output::Profiles(list) = page.read(Op::ProfileList)? else {
                return Err(UNEXPECTED.into());
            };
            Ok(list
                .profiles
                .into_iter()
                .map(|p| Profile {
                    id: p.id.to_string(),
                    name: p.name,
                    url: p.subscription_url.redacted(),
                    active: p.active,
                    updated: p.last_success_at_unix_ms,
                    next: p.next_refresh_at_unix_ms,
                    error: p.last_error.map(|failure| failure.message),
                })
                .collect())
        })
        .await
    }

    /// Search all members of a group and return a window of matching rows.
    pub async fn nodes(
        revision: String,
        group: String,
        filter: NodeFilter,
        offset: usize,
        reload: bool,
    ) -> Result<NodePage, String> {
        let page = details();
        worker(move || page.nodes(revision, group, filter, offset, reload)).await
    }

    /// Search the complete ordered Local Rule Set.
    pub async fn rules(revision: String, query: String, offset: usize) -> Result<RulePage, String> {
        let page = details();
        worker(move || page.rules(revision, query, offset)).await
    }

    /// Use the real rule parser for the save preview.
    pub fn target(value: String) -> Option<String> {
        let rule = RuleString::new(value, RULE_STRING_MAX_BYTES).ok()?;
        parse_rule(&rule)
            .ok()
            .map(|parsed| parsed.policy_target.to_owned())
    }

    /// Filter the most recent bounded connection snapshot.
    pub async fn connections(query: String) -> Result<Vec<Connection>, String> {
        worker(move || Ok(Watch::connections(&query))).await
    }

    /// Read a bounded log tail only while the Logs page is visible.
    pub async fn logs(after: Option<String>) -> Result<LogBatch, String> {
        let page = details();
        worker(move || {
            let after = after.and_then(|s| s.parse::<u64>().ok());
            let tail = ipc()?
                .log_tail_cancellable(after, &page.cancel)
                .map_err(message)?;
            Ok(LogBatch {
                cursor: tail
                    .sequence_horizon
                    .or(tail.latest_sequence)
                    .or(after)
                    .map(|id| id.to_string()),
                dropped: tail.dropped_total,
                gap: tail.gap,
                rows: tail
                    .records
                    .into_iter()
                    .map(|r| LogLine {
                        id: r.sequence.to_string(),
                        time: r.timestamp_unix_ms,
                        level: r.level,
                        source: r.source,
                        message: r.message,
                    })
                    .collect(),
            })
        })
        .await
    }
}
