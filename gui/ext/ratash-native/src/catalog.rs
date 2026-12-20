//! Keep full catalogs in the native client. Only the requested window crosses into JS.
use std::collections::HashSet;
use std::sync::{Arc, Mutex};

use nsh_core::prelude::JsObject;
use ratash::application::{
    LatencyFreshness, LatencyProbeStatus, PolicyTargetValidation, ProxyAvailability,
    ProxyGroupSummary, ProxyMemberKind, ProxyNodeSource,
};

use super::{CANCELLED, Details, Op, Output, UNEXPECTED};

const PAGE: usize = 96;

#[derive(Default)]
pub struct Catalog {
    nodes: Arc<NodeCache>,
    rules: Mutex<Option<Rules>>,
}

#[derive(Default)]
struct NodeCache {
    snapshot: Mutex<Option<Nodes>>,
    refresh: Mutex<()>,
}

impl Catalog {
    pub fn retain_nodes(&self) -> Self {
        Self {
            nodes: self.nodes.clone(),
            ..Self::default()
        }
    }
}

struct Nodes {
    revision: String,
    group: Group,
    groups: Vec<Group>,
    rows: Vec<(String, Node)>,
    order: Option<NodeOrder>,
}

struct NodeOrder {
    filter: NodeFilter,
    indices: Vec<usize>,
    selected: Option<usize>,
}

#[derive(Clone, PartialEq, JsObject)]
pub struct NodeFilter {
    query: String,
    order: String,
    favorites: Option<Vec<String>>,
    cached: bool,
}

struct Rules {
    revision: String,
    rows: Vec<(String, Rule)>,
}

#[derive(Clone, JsObject)]
pub struct Group {
    id: String,
    name: String,
    kind: String,
    selectable: bool,
}

impl From<ProxyGroupSummary> for Group {
    fn from(group: ProxyGroupSummary) -> Self {
        Self {
            id: group.id.as_str().to_owned(),
            name: group.name,
            kind: group.proxy_type,
            selectable: group.selectable,
        }
    }
}

#[derive(Clone, JsObject)]
pub struct Node {
    id: Option<String>,
    name: String,
    kind: String,
    provider: Option<String>,
    issue: Option<String>,
    group: bool,
    selected: bool,
    delay: Option<u64>,
    tested: Option<u64>,
    stale: bool,
    can_test: bool,
    queued: bool,
    testing: bool,
    failed: bool,
}

#[derive(JsObject)]
pub struct NodePage {
    group: Group,
    groups: Vec<Group>,
    rows: Vec<Node>,
    total: usize,
    selected: Option<Node>,
    selected_index: Option<usize>,
}

#[derive(Clone, JsObject)]
pub struct Rule {
    index: usize,
    text: String,
    kind: String,
    value: String,
    target: String,
    valid: bool,
}

#[derive(JsObject)]
pub struct RulePage {
    rows: Vec<Rule>,
    total: usize,
    count: usize,
}

impl Details {
    pub fn nodes(
        &self,
        revision: String,
        group: String,
        mut filter: NodeFilter,
        offset: usize,
        reload: bool,
    ) -> Result<NodePage, String> {
        filter.query = filter.query.trim().to_lowercase();
        let catalog = &self.catalog.nodes;
        let cached_page = || {
            let mut cache = catalog
                .snapshot
                .lock()
                .unwrap_or_else(std::sync::PoisonError::into_inner);
            cache
                .as_mut()
                .filter(|data| {
                    data.revision == revision
                        && (group.is_empty() || data.group.id == group || data.group.name == group)
                })
                .map(|data| data.page(&filter, offset))
        };
        // Only an explicitly disconnected window can browse its last group.
        // A cache miss must never open a connection to the Supervisor.
        if filter.cached {
            return cached_page().ok_or_else(|| "Reconnect to reload these nodes.".to_owned());
        }
        // Search and scroll the previous snapshot while a complete IPC refresh
        // is in progress. Only one worker may replace the native snapshot.
        if !reload && let Some(page) = cached_page() {
            return Ok(page);
        }
        let _writer = catalog
            .refresh
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if !reload && let Some(page) = cached_page() {
            return Ok(page);
        }
        let Output::Proxies(list) = self.read(Op::ProxyList { group })? else {
            return Err(UNEXPECTED.into());
        };
        let rows = list
            .nodes
            .into_iter()
            .map(|n| {
                let provider = match n.source {
                    Some(ProxyNodeSource::Provider { provider_name }) => Some(provider_name),
                    _ => None,
                };
                let issue = match n.member_kind {
                    ProxyMemberKind::Missing => Some("Missing node"),
                    ProxyMemberKind::Ambiguous => Some("Ambiguous name"),
                    ProxyMemberKind::ProviderUnavailable => Some("Provider unavailable"),
                    _ if n.availability != ProxyAvailability::Available => Some("Unavailable"),
                    _ => None,
                }
                .map(str::to_owned);
                let group = n.member_kind == ProxyMemberKind::Group;
                // The scheduler queues every eligible Node before its first sample.
                // Built-in actions can be selected but never enter that queue.
                let can_test = n.id.is_some() && n.probe_status != LatencyProbeStatus::NotSampled;
                let kind = n
                    .proxy_type
                    .unwrap_or_else(|| if group { "Group" } else { "Unknown" }.into());
                let search = format!(
                    "{} {} {}",
                    n.name,
                    kind,
                    provider.as_deref().unwrap_or_default()
                )
                .to_lowercase();
                (
                    search,
                    Node {
                        id: n.id.map(|id| id.as_str().to_owned()),
                        name: n.name,
                        kind,
                        provider,
                        issue,
                        group,
                        selected: n.selected,
                        delay: n.delay_ms,
                        tested: n.sampled_at_unix_ms,
                        stale: n.freshness == LatencyFreshness::Stale,
                        can_test,
                        queued: n.probe_status == LatencyProbeStatus::Queued,
                        testing: n.probe_status == LatencyProbeStatus::InFlight,
                        failed: n.probe_status == LatencyProbeStatus::Failed,
                    },
                )
            })
            .collect();
        let mut nodes = Nodes {
            order: None,
            revision,
            group: list.group.into(),
            groups: list
                .groups
                .into_iter()
                .filter(|g| g.name != "GLOBAL")
                .map(Group::from)
                .collect(),
            rows,
        };
        let page = nodes.page(&filter, offset);
        let mut snapshot = catalog
            .snapshot
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if self.cancel.is_cancelled() {
            return Err(CANCELLED.into());
        }
        *snapshot = Some(nodes);
        Ok(page)
    }

    pub fn rules(
        &self,
        revision: String,
        query: String,
        offset: usize,
    ) -> Result<RulePage, String> {
        let mut cache = self
            .catalog
            .rules
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if cache.as_ref().is_none_or(|r| r.revision != revision) {
            let Output::Rules(list) = self.read(Op::RuleList)? else {
                return Err(UNEXPECTED.into());
            };
            let rows = list
                .rules
                .into_iter()
                .map(|r| {
                    (
                        r.rule_string.to_lowercase(),
                        Rule {
                            index: r.index,
                            text: r.rule_string,
                            kind: r.rule_type,
                            value: r.payload.unwrap_or_default(),
                            target: r.policy_target,
                            valid: r.policy_target_validation == PolicyTargetValidation::Valid,
                        },
                    )
                })
                .collect();
            *cache = Some(Rules { revision, rows });
        }
        let rules = cache.as_ref().ok_or(UNEXPECTED)?;
        let needle = query.trim().to_lowercase();
        let mut total = 0;
        let mut rows = Vec::new();
        for (search, row) in &rules.rows {
            if search.contains(&needle) {
                if total >= offset && rows.len() < PAGE {
                    rows.push(row.clone());
                }
                total += 1;
            }
        }
        Ok(RulePage {
            rows,
            total,
            count: rules.rows.len(),
        })
    }
}

impl Nodes {
    fn page(&mut self, filter: &NodeFilter, offset: usize) -> NodePage {
        let rows = &self.rows;
        // Keep one ordering per snapshot. Scrolling should only clone a page.
        if self.order.as_ref().is_some_and(|o| o.filter != *filter) {
            self.order = None;
        }
        let order = self.order.get_or_insert_with(|| {
            let favorites = filter
                .favorites
                .as_ref()
                .map(|ids| ids.iter().collect::<HashSet<_>>());
            let mut indices: Vec<_> = (0..rows.len())
                .filter(|&i| {
                    let (text, row) = &rows[i];
                    text.contains(&filter.query)
                        && favorites
                            .as_ref()
                            .is_none_or(|ids| row.id.as_ref().is_some_and(|id| ids.contains(id)))
                })
                .collect();
            if filter.order == "Name" {
                // Sort by the title beside the flag, not the regional indicator.
                indices.sort_by_cached_key(|&i| {
                    rows[i]
                        .1
                        .name
                        .trim_start()
                        .trim_start_matches(|c| ('\u{1f1e6}'..='\u{1f1ff}').contains(&c))
                        .trim_start()
                        .to_lowercase()
                });
            } else if filter.order == "Latency" {
                indices.sort_by_key(|&i| {
                    let row = &rows[i].1;
                    (
                        row.issue.is_some(),
                        row.delay.is_none(),
                        row.stale,
                        row.delay,
                    )
                });
            }
            let selected = indices.iter().position(|&i| rows[i].1.selected);
            NodeOrder {
                filter: filter.clone(),
                indices,
                selected,
            }
        });
        let selected = if offset == 0 {
            rows.iter()
                .find(|(_, node)| node.selected)
                .map(|(_, node)| node)
        } else {
            None
        };
        NodePage {
            group: self.group.clone(),
            groups: if offset == 0 {
                self.groups.clone()
            } else {
                Vec::new()
            },
            total: order.indices.len(),
            rows: order
                .indices
                .iter()
                .skip(offset)
                .take(PAGE)
                .map(|&i| rows[i].1.clone())
                .collect(),
            selected: selected.cloned(),
            selected_index: order.selected,
        }
    }
}
