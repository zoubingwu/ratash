//! Keep full catalogs in the native client. Only the requested window crosses into JS.
use std::sync::Mutex;

use nsh_core::prelude::JsObject;
use ratash::application::{
    LatencyFreshness, LatencyProbeStatus, PolicyTargetValidation, ProxyAvailability,
    ProxyGroupSummary, ProxyMemberKind, ProxyNodeSource,
};

use super::{Details, Op, Output, UNEXPECTED};

const PAGE: usize = 96;

#[derive(Default)]
pub struct Catalog {
    nodes: Mutex<Option<Nodes>>,
    refresh_nodes: Mutex<()>,
    rules: Mutex<Option<Rules>>,
}

struct Nodes {
    revision: String,
    group: Group,
    groups: Vec<Group>,
    rows: Vec<(String, Node)>,
    order: Option<NodeOrder>,
}

struct NodeOrder {
    query: String,
    by_delay: bool,
    indices: Vec<usize>,
    selected: Option<usize>,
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
    selected: Option<String>,
    selected_id: Option<String>,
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
        query: String,
        by_delay: bool,
        offset: usize,
        reload: bool,
    ) -> Result<NodePage, String> {
        let cached_page = || {
            let mut cache = self
                .catalog
                .nodes
                .lock()
                .unwrap_or_else(std::sync::PoisonError::into_inner);
            cache
                .as_mut()
                .filter(|data| {
                    data.revision == revision
                        && (group.is_empty() || data.group.id == group || data.group.name == group)
                })
                .map(|data| data.page(&query, by_delay, offset))
        };
        // Search and scroll the previous snapshot while a complete IPC refresh
        // is in progress. Only one worker may replace the native snapshot.
        if !reload && let Some(page) = cached_page() {
            return Ok(page);
        }
        let _writer = self
            .catalog
            .refresh_nodes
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
        let page = nodes.page(&query, by_delay, offset);
        *self
            .catalog
            .nodes
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner) = Some(nodes);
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
    fn page(&mut self, query: &str, by_delay: bool, offset: usize) -> NodePage {
        let query = query.trim().to_lowercase();
        let rows = &self.rows;
        // Keep one ordering per snapshot. Scrolling should only clone a page.
        if self
            .order
            .as_ref()
            .is_some_and(|o| o.query != query || o.by_delay != by_delay)
        {
            self.order = None;
        }
        let order = self.order.get_or_insert_with(|| {
            let mut indices: Vec<_> = (0..rows.len())
                .filter(|&i| rows[i].0.contains(&query))
                .collect();
            if by_delay {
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
                query,
                by_delay,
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
            selected: selected.map(|n| n.name.clone()),
            selected_id: selected.and_then(|n| n.id.clone()),
            selected_index: order.selected,
        }
    }
}
