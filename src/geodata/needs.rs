//! Select databases from the effective rules and DNS policy, never from URLs
//! supplied by the subscription.
use serde::{Deserialize, Serialize};
use serde_yaml_ng::Value;

use super::GeoDataError;

#[derive(Clone, Copy, Debug, Default, Deserialize, Serialize, PartialEq, Eq)]
#[serde(deny_unknown_fields)]
pub(crate) struct Needs {
    country: bool,
    dat: bool,
    site: bool,
    asn: bool,
}

impl Needs {
    pub(crate) const OFFLINE: Self = Self {
        country: true,
        site: true,
        dat: false,
        asn: false,
    };

    pub(crate) fn includes(self, name: &str) -> bool {
        match name {
            "Country.mmdb" => self.country,
            "GeoIP.dat" => self.dat,
            "GeoSite.dat" => self.site,
            "ASN.mmdb" => self.asn,
            _ => false,
        }
    }

    pub(crate) fn from_yaml(yaml: &str) -> Result<Self, GeoDataError> {
        let doc: Value =
            serde_yaml_ng::from_str(yaml).map_err(|_| GeoDataError::InvalidManifest)?;
        let mut needs = Self::default();
        let dat = doc["geodata-mode"].as_bool().unwrap_or(false);
        for section in [
            "rules",
            "sub-rules",
            "rule-providers",
            "dns",
            "sniffer",
            "tun",
            "hosts",
        ] {
            needs.scan(&doc[section], dat);
        }
        let dns = &doc["dns"];
        if dns["fallback"].as_sequence().is_some_and(|v| !v.is_empty()) {
            if dns["fallback-filter"]["geoip"].as_bool().unwrap_or(true) {
                needs.ip(dat);
            }
            needs.site |= dns["fallback-filter"]["geosite"]
                .as_sequence()
                .is_some_and(|v| !v.is_empty());
        }
        // Classical rule providers can contain nested rules outside the YAML.
        if doc["rule-providers"].as_mapping().is_some_and(|providers| {
            providers.values().any(|v| {
                v["behavior"].as_str() == Some("classical") && v["type"].as_str() != Some("inline")
            })
        }) {
            needs.asn = true;
            needs.site = true;
            needs.ip(dat);
        }
        Ok(needs)
    }

    fn ip(&mut self, dat: bool) {
        self.dat |= dat;
        self.country |= !dat;
    }

    fn scan(&mut self, value: &Value, dat: bool) {
        match value {
            Value::String(text) => {
                for part in text.split('(') {
                    let Some((kind, _)) = part.trim().split_once([',', ':']) else {
                        continue;
                    };
                    match kind.trim().to_ascii_uppercase().as_str() {
                        "IP-ASN" | "SRC-IP-ASN" => self.asn = true,
                        "GEOIP" | "SRC-GEOIP" => self.ip(dat),
                        "GEOSITE" => self.site = true,
                        _ => {}
                    }
                }
            }
            Value::Mapping(map) => {
                for (key, value) in map {
                    self.scan(key, dat);
                    self.scan(value, dat);
                }
            }
            Value::Sequence(seq) => seq.iter().for_each(|item| self.scan(item, dat)),
            Value::Tagged(inner) => self.scan(&inner.value, dat),
            _ => {}
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_effective_geo_references_request_databases() {
        let plain = "proxies: [{name: 'IP-ASN,1'}]\nrules: ['MATCH,DIRECT']";
        assert_eq!(Needs::from_yaml(plain).unwrap(), Needs::default());
        let rules = "rules: ['GEOIP,CN,DIRECT', 'GEOSITE,cn,DIRECT']";
        assert_eq!(Needs::from_yaml(rules).unwrap(), Needs::OFFLINE);
        let nested = "geodata-mode: true
sub-rules:
  vpn: ['AND,((SRC-IP-ASN,123),(GEOIP,CN)),DIRECT']
dns:
  nameserver-policy: {'geosite:cn': '1.1.1.1'}";
        assert_eq!(
            Needs::from_yaml(nested).unwrap(),
            Needs {
                country: false,
                dat: true,
                site: true,
                asn: true
            }
        );
        let fallback = "geodata-mode: true\ndns: {fallback: ['1.1.1.1']}";
        assert_eq!(
            Needs::from_yaml(fallback).unwrap(),
            Needs {
                dat: true,
                ..Needs::default()
            }
        );
    }
}
