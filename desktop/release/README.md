# macOS DMG signing and notarization

## Needs an Apple Developer account (paid program)

- A "Developer ID Application" certificate with its private key in the keychain.
- An App Store Connect API key (`AuthKey_<id>.p8`) with its key id and issuer id.

Keep the `.p8` file outside the repo.

## Env

| Variable | Value |
| --- | --- |
| `APPLE_SIGNING_IDENTITY` | `Developer ID Application: Name (TEAMID)` or the certificate SHA-1 |
| `APPLE_API_KEY` | API key id |
| `APPLE_API_ISSUER` | issuer id |
| `APPLE_API_KEY_PATH` | path to the `.p8` file |
| `NOTARY_TIMEOUT` | optional, wait per submission, default `30m` |

## Build the app

The bundle ships `levelrail-cli` built from the same commit. Build it first, then pass the extra config:

```sh
cd desktop
release/build-cli.sh   # host target; pass aarch64-apple-darwin or x86_64-apple-darwin to pick one
cargo tauri build --bundles app --config src-tauri/tauri.bundle.conf.json
```

The CLI is stamped with the version in `.github/release-please/.release-please-manifest.json`
(override with `APP_RELEASE_VERSION`), and setup downloads that release's control plane.
The signing script refuses an app without it and checks its signature separately.

## Run

```sh
./sign-notarize-macos.sh --out dist path/to/Levelrail.app   # or an unsigned .dmg
./sign-notarize-macos.sh --dry-run --out dist path/to/Levelrail.app
```

Steps: copy the app, sign inside out with the hardened runtime and
`entitlements.plist`, notarize and staple the app, build and sign the DMG,
notarize and staple the DMG, then check with `codesign`, `stapler` and `spctl`.
The DMG is written only if every step passes, and an existing file is never overwritten.

## Notes

- `--dry-run` needs no account. It signs ad-hoc, skips notarization, stapling and
  `spctl`, and names the file `*_adhoc.dmg`. Do not distribute it.
- The DMG is rebuilt (app plus an Applications link), so a custom layout in an input DMG is lost.
- `entitlements.plist` is empty. Add a key only when a hardened runtime failure proves it is needed.
- Updater archives are not covered. Build them from the signed, stapled app.
