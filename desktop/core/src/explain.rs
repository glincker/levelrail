//! Turns CLI and probe errors into plain words. The original text is always kept in `detail`.

use serde::Serialize;

/// What the app can offer to do about it.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Fix {
    Retry,
    /// Stop, then start.
    Restart,
    /// Stop now; it is not safe to leave it running.
    Stop,
    /// Delete the half set up VM and create it again, after asking.
    Recreate,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Problem {
    pub code: &'static str,
    pub message: &'static str,
    pub fix: Fix,
    /// The untouched technical text.
    pub detail: String,
}

type Rule = (&'static str, fn(&str) -> bool, Fix, &'static str);

fn any(text: &str, needles: &[&str]) -> bool {
    needles.iter().any(|n| text.contains(n))
}

fn local_address(text: &str) -> bool {
    any(text, &["//levelrail.localhost", "//localhost", "//127.0.0.1"])
}

/// First match wins, so the more specific rules come first. Needles are lower case.
const RULES: &[Rule] = &[
    ("busy_elsewhere", |t| t.contains("another operation on this vm is already in progress"), Fix::Retry,
        "Levelrail is already busy setting up, starting or changing. Wait for it to finish. Nothing was interrupted."),
    ("isolation_unconfirmed", |t| t.contains("could not be confirmed stopped"), Fix::Stop,
        "A safety check failed and Levelrail could not confirm that it stopped. Press Stop now."),
    ("setup_stuck", |t| t.contains("recreate it with"), Fix::Recreate,
        "Levelrail is only half set up and trying again has not finished it. It has to be set up again from the start. It holds no apps or data yet."),
    ("isolation_failed", |t| t.contains("isolation") && any(t, &["check failed", "recheck failed"]), Fix::Retry,
        "A safety check failed, so Levelrail was stopped to protect your Mac."),
    ("setup_unfinished", |t| t.contains("setup is unfinished"), Fix::Retry,
        "Setup did not finish. Trying again carries on where it stopped. Keep your Mac awake and online."),
    ("address_taken", |t| t.contains("another program on this mac is listening"), Fix::Restart,
        "Another app on this Mac is using the address Levelrail needs, so Levelrail is not opened. Quit that app if you know which one, then restart Levelrail."),
    ("address_lost", |t| t.contains("is not holding") && any(t, &["[::1]", "ipv6"]), Fix::Restart,
        "Levelrail lost part of its private connection on this Mac, so it is not safe to open yet. A restart repairs it."),
    ("restart_needed", |t| t.contains("vm stop") && t.contains("vm start") || t.contains("stop and start the vm"), Fix::Restart,
        "Levelrail has to restart before it can carry on."),
    ("damaged_download", |t| any(t, &["did not match its published checksum", "checksum mismatch", "does not match the pinned"]), Fix::Retry,
        "The download arrived damaged or altered, so it was not used. Trying again downloads a fresh copy."),
    ("sign_in_missing", |t| t.contains("no sign in file"), Fix::Retry,
        "There are no saved sign-in details. Press Open Levelrail to create your account or sign in."),
    ("insecure_address", |t| t.contains("https is required"), Fix::Retry,
        "The address has to start with https://."),
    ("address_has_password", |t| t.contains("must not contain a username or password"), Fix::Retry,
        "Leave the username and password out of the address."),
    ("address_invalid", |t| t.contains("enter a valid url"), Fix::Retry,
        "That does not look like a web address. It should look like https://levelrail.example.com."),
    ("server_exists", |t| t.contains("profile for this url already exists"), Fix::Retry,
        "That server is already in your list."),
    ("local_unreachable", |t| t.contains("is not reachable") && local_address(t), Fix::Retry,
        "Levelrail did not answer. Give it a moment, then try again."),
    ("server_unreachable", |t| t.contains("is not reachable"), Fix::Retry,
        "That server did not answer. Check the address and your internet connection."),
    ("disk_full", |t| any(t, &["no space left", "disk is full", "not enough disk"]), Fix::Retry,
        "Your Mac is out of disk space. Free some space, then try again."),
    ("network", |t| any(t, &["curl:", "could not resolve host", "no such host", "failed to connect", "network is unreachable", "tls handshake", "download stalled"]), Fix::Retry,
        "The download did not get through. Check your internet connection, then try again."),
    ("port_taken", |t| any(t, &["address already in use", "is already in use", "port is in use", "is not usable"]), Fix::Retry,
        "Another app on this Mac is using an address Levelrail needs."),
    ("slow", |t| any(t, &["timed out", "did not become ready in time", "did not answer in time", "deadline exceeded"]), Fix::Retry,
        "This took longer than expected. Your Mac may be busy. Try again in a moment."),
    ("busy", |t| t.contains("already running") && t.contains("setup"), Fix::Retry,
        "Setup is already running. Give it a few minutes."),
    ("missing_app_part", |t| any(t, &["levelrail-cli is not installed"]), Fix::Retry,
        "A part of Levelrail is missing from this computer."),
    ("unsupported_mac", |t| t.contains("needs a mac with apple silicon") || t.contains("not supported on this platform"), Fix::Retry,
        "Running Levelrail here needs a Mac with an Apple chip (M1 or newer)."),
    ("missing_helper", |t| any(t, &["needs lima", "limactl not found", "limactl was not found"]), Fix::Retry,
        "A helper that Levelrail needs is not on this Mac."),
    ("development_build", |t| any(t, &["not a release build", "release has no checksum"]), Fix::Retry,
        "This copy of the app cannot download Levelrail. Install an official release of the app."),
    ("out_of_date", |t| any(t, &["update it", "unknown command", "flag provided but not defined"]), Fix::Retry,
        "Part of Levelrail is out of date. Update the app, then try again."),
    ("not_running", |t| any(t, &["it is not running", "vm is not running", "start it first"]), Fix::Retry,
        "Levelrail is not running. Start it first."),
];

const UNKNOWN: &str = "Something went wrong. Trying again often helps. The details below say what happened.";

pub fn explain(raw: &str) -> Problem {
    let text = raw.to_lowercase();
    let (code, fix, message) = RULES
        .iter()
        .find(|(_, matches, ..)| matches(&text))
        .map(|(code, _, fix, message)| (*code, *fix, *message))
        .unwrap_or(("unknown", Fix::Retry, UNKNOWN));
    Problem { code, message, fix, detail: raw.to_string() }
}

/// The dashboard opened, but the one time setup code could not be filled in.
pub fn setup_code_missing(why: &str) -> Problem {
    Problem {
        code: "setup_code_missing",
        message: "Levelrail opened, but the one-time setup code could not be filled in. Close that window and open it again in a moment.",
        fix: Fix::Retry,
        detail: format!("The setup code could not be filled in ({why}). To read it by hand, run `levelrail-cli vm shell`, then `sudo env APP_DATA_DIR=/var/lib/levelrail/data /usr/local/bin/levelrail setup-token --plain`."),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[track_caller]
    fn check(raw: &str, code: &str, fix: Fix) {
        let p = explain(raw);
        assert_eq!((p.code, p.fix), (code, fix), "{raw}");
        assert_eq!(p.detail, raw, "the original text is kept");
    }

    #[test]
    fn held_back_links_offer_a_restart() {
        check("the VM is not holding [::1]:8080, which a browser tries first, so another program could take it. Run `levelrail vm stop` and `levelrail vm start`", "address_lost", Fix::Restart);
        check("the VM is not holding the dashboard port on IPv6 ([::1]), which a browser tries first; stop and start the VM", "address_lost", Fix::Restart);
        check("another program on this Mac is listening on [::1]:8080, where a browser would send the page. Quit it, or run `levelrail-cli vm stop` and `levelrail-cli vm start`", "address_taken", Fix::Restart);
        check("another program on this Mac is listening on the dashboard port over IPv6; quit it, or stop and start the VM", "address_taken", Fix::Restart);
        check("shared folders changed since the last start; run `levelrail-cli vm stop` and `levelrail-cli vm start` first", "restart_needed", Fix::Restart);
    }

    #[test]
    fn a_refused_second_operation_offers_no_restart() {
        check("another operation on this VM is already in progress (init, since x). Nothing was changed: wait for it to finish, or force a stop with `levelrail-cli vm stop --force`", "busy_elsewhere", Fix::Retry);
    }

    #[test]
    fn unfinished_setup_is_resumed_then_recreated() {
        check("x vm start: guest isolation status did not appear in time; the VM was stopped (limit 20m0s). Setup is unfinished (last step: docker): `x vm start` resumes it, or `x vm recreate` starts over", "setup_unfinished", Fix::Retry);
        check("x vm start: start failed, VM stopped: boom. The VM is only half set up and resuming has not completed it (last step: docker): recreate it with `x vm recreate` (it holds no apps or data yet)", "setup_stuck", Fix::Recreate);
    }

    #[test]
    fn safety_failures() {
        check("isolation recheck failed (x) AND THE VM COULD NOT BE CONFIRMED STOPPED; run `levelrail-cli vm stop` now", "isolation_unconfirmed", Fix::Stop);
        check("The VM was stopped: isolation check failed (port open)", "isolation_failed", Fix::Retry);
    }

    #[test]
    fn common_failures() {
        for (raw, code) in [
            ("the download did not match its published checksum", "damaged_download"),
            ("curl: (6) Could not resolve host: github.com", "network"),
            ("write: no space left on device", "disk_full"),
            ("timed out after 300 seconds", "slow"),
            ("the local instance did not become ready in time", "slow"),
            ("levelrail-cli is not installed", "missing_app_part"),
            ("needs a Mac with Apple silicon", "unsupported_mac"),
            ("needs Lima, which runs the VM", "missing_helper"),
            ("this CLI is not a release build; install a released levelrail-cli", "development_build"),
            ("unreadable status from the CLI; update it", "out_of_date"),
            ("http://levelrail.localhost:8090 is not reachable: Connection refused", "local_unreachable"),
            ("https://lr.example.com is not reachable: timed out", "server_unreachable"),
            ("https is required (http is only allowed for localhost and 127.0.0.1)", "insecure_address"),
            ("a profile for this URL already exists", "server_exists"),
            ("this runtime has no sign in file. Press Open to create your account or sign in", "sign_in_missing"),
            ("something nobody planned for", "unknown"),
        ] {
            check(raw, code, Fix::Retry);
        }
    }

    #[test]
    fn messages_carry_no_jargon() {
        let setup = setup_code_missing("x").message;
        for message in RULES.iter().map(|r| r.3).chain([UNKNOWN, setup]) {
            let lower = message.to_lowercase();
            for word in ["vm", "ipv6", "::1", "binary", "control plane", "levelrail-cli", "port", "limactl", "lima"] {
                let found = lower.split(|c: char| !c.is_ascii_alphanumeric() && c != '-').any(|w| w == word) || (word.contains([' ', ':']) && lower.contains(word));
                assert!(!found, "{word} in: {message}");
            }
        }
    }
}
