use std::fs;
use std::path::PathBuf;

use ratash::production::RATASH_CODE_IDENTIFIER;

fn project_path(path: &str) -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(path)
}

#[test]
fn package_signing_uses_the_runtime_peer_identifier() {
    let script = fs::read_to_string(project_path("scripts/package-macos.sh"))
        .expect("package script should be readable");
    let signing_argument = format!("--identifier '{RATASH_CODE_IDENTIFIER}'");

    assert!(script.contains(&signing_argument));
    assert!(script.contains("--options runtime"));
}

#[test]
fn personal_package_uses_the_local_unsigned_runtime_identity() {
    let script = fs::read_to_string(project_path("scripts/package-local-macos.sh"))
        .expect("personal package script should be readable");

    assert!(script.contains("--no-default-features"));
    assert!(script.contains("--features local-unsigned"));
    assert!(script.contains("--identifier 'ratash'"));
    assert!(script.contains("--options runtime"));
    assert!(script.contains("--sign -"));
    assert!(script.contains("codesign --verify --strict"));
}

#[test]
fn release_uses_the_production_identity_and_requires_notarization() {
    let ci = fs::read_to_string(project_path(".github/workflows/ci.yml")).unwrap();
    let signing = fs::read_to_string(project_path("scripts/sign-release-macos.sh")).unwrap();
    let notary = fs::read_to_string(project_path("scripts/notarize-release-macos.sh")).unwrap();
    let release = fs::read_to_string(project_path(".github/workflows/release.yml")).unwrap();

    assert!(ci.contains("TARGET: aarch64-apple-darwin"));
    assert!(ci.contains(r#"cargo build --locked --release --target "$TARGET""#));
    assert!(!ci.contains("macos-15-intel"));
    assert!(!signing.contains("local-unsigned"));
    assert!(signing.contains("--application-identity"));
    assert!(signing.contains("--installer-identity"));
    assert!(signing.contains("security delete-keychain"));
    assert!(notary.contains("notary submit"));
    assert!(notary.contains(r#".status == "Accepted""#));
    assert!(notary.contains("stapler staple"));
    assert!(release.contains("environment: release"));
    assert!(release.contains("verify-release-macos.sh"));
    assert!(release.contains("needs: [prepare, verify, desktop, restore]"));
    assert!(release.contains("needs.verify.result == 'success' && (needs.desktop.result == 'success' || needs.restore.result == 'success')"));
    assert!(!release.contains("local-unsigned"));
}

#[test]
fn macos_ci_exercises_the_local_unsigned_policy() {
    let workflow = fs::read_to_string(project_path(".github/workflows/ci.yml"))
        .expect("CI workflow should be readable");

    assert!(workflow.contains(
        "cargo test --locked --all-targets --no-default-features --features local-unsigned"
    ));
}
