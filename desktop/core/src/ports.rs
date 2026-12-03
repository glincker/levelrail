//! Port findings and changes, as the CLI reports them. The app never probes or picks ports itself.

use crate::local::{reason, Output};
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Row {
    pub role: String,
    pub label: String,
    pub requested: u32,
    pub state: String,
    pub holder: String,
    pub recommended: u32,
    pub reason: String,
    pub current: u32,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct Report {
    pub runtime: String,
    pub exists: bool,
    pub running: bool,
    pub min_port: u32,
    pub roles: Vec<Row>,
    pub notes: Vec<String>,
}

/// Only port numbers come from the page; flag names are fixed here.
#[derive(Debug, Clone, Copy, Default, Deserialize)]
#[serde(default)]
pub struct Choice {
    pub dashboard: Option<u16>,
    pub http: Option<u16>,
    pub https: Option<u16>,
}

impl Choice {
    fn flags(self, names: [&str; 3]) -> Vec<String> {
        names
            .iter()
            .zip([self.dashboard, self.http, self.https])
            .filter_map(|(name, port)| Some([name.to_string(), port.filter(|p| *p > 0)?.to_string()]))
            .flatten()
            .collect()
    }
}

fn join(base: &[&str], rest: Vec<String>) -> Vec<String> {
    base.iter().map(|s| s.to_string()).chain(rest).collect()
}

/// `runtime` is "vm" or "dev".
pub fn report_args(runtime: &str, c: Choice) -> Vec<String> {
    join(&["ports", "--runtime", runtime, "--json"], c.flags(["--dashboard", "--http", "--https"]))
}

/// The restart is confirmed only when the person confirmed it; otherwise the CLI refuses.
pub fn set_args(runtime: &str, c: Choice, confirmed: bool) -> Vec<String> {
    let mut a = join(&["ports", "set", "--runtime", runtime, "--json"], c.flags(["--dashboard", "--http", "--https"]));
    if confirmed {
        a.push("--yes".into());
    }
    a
}

pub fn vm_init_args(bin: &str, c: Choice) -> Vec<String> {
    // The VM forwards no app HTTPS port, so that choice is dropped.
    let c = Choice { https: None, ..c };
    join(&["vm", "init", "--control-plane-bin", bin], c.flags(["--dashboard-port", "--ingress-port", ""]))
}

pub fn dev_start_args(c: Choice) -> Vec<String> {
    join(&["dev", "start", "--no-open"], c.flags(["--port", "--http-port", "--https-port"]))
}

/// A report with no usable port still carries its findings, so stdout is read first.
pub fn parse_report(o: &Output) -> Result<Report, String> {
    match serde_json::from_str::<Report>(&o.stdout) {
        Ok(r) if !r.roles.is_empty() => Ok(r),
        _ if !o.ok => Err(reason(&o.stderr)),
        _ => Err("unreadable port report from the CLI; update it".into()),
    }
}

#[derive(Deserialize)]
struct Change {
    #[serde(default)]
    message: String,
}

/// The CLI's own words, for success and for what was restored after a failure.
pub fn parse_change(o: &Output) -> Result<String, String> {
    let message = serde_json::from_str::<Change>(&o.stdout).map(|c| c.message).unwrap_or_default();
    match (o.ok, message.is_empty()) {
        (true, false) => Ok(message),
        (true, true) => Err("unreadable answer from the CLI; update it".into()),
        (false, false) => Err(message),
        (false, true) => Err(reason(&o.stderr)),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn out(ok: bool, stdout: &str, stderr: &str) -> Output {
        Output { ok, stdout: stdout.into(), stderr: stderr.into() }
    }

    #[test]
    fn arguments_carry_only_chosen_ports() {
        let c = Choice { dashboard: Some(9000), http: Some(0), https: Some(9443) };
        assert_eq!(report_args("dev", c), ["ports", "--runtime", "dev", "--json", "--dashboard", "9000", "--https", "9443"]);
        assert!(!set_args("vm", c, false).contains(&"--yes".to_string()));
        assert_eq!(set_args("vm", c, true).last().unwrap(), "--yes");
        assert_eq!(vm_init_args("/b", c), ["vm", "init", "--control-plane-bin", "/b", "--dashboard-port", "9000"]);
        assert_eq!(dev_start_args(Choice::default()), ["dev", "start", "--no-open"]);
    }

    #[test]
    fn reports_and_changes() {
        let r = parse_report(&out(false, r#"{"runtime":"vm","roles":[{"role":"dashboard","state":"in_use","holder":"ssh","requested":8080,"recommended":8081}]}"#, "x")).unwrap();
        assert_eq!(r.roles[0].holder, "ssh");
        assert_eq!(parse_report(&out(false, "", "a\nno limactl\n")), Err("no limactl".into()));
        assert!(parse_report(&out(true, "{}", "")).is_err());
        assert_eq!(parse_change(&out(true, r#"{"message":"Ports changed."}"#, "")), Ok("Ports changed.".into()));
        assert_eq!(parse_change(&out(false, r#"{"message":"restored"}"#, "other")), Err("restored".into()));
        assert_eq!(parse_change(&out(false, "", "boom")), Err("boom".into()));
    }
}
