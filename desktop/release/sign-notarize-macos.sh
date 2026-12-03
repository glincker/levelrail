#!/bin/bash
# Signs a Tauri .app (or the app inside a DMG), builds a DMG, notarizes and staples both.
# The input is never modified, and nothing lands in the output dir unless every check passes.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: sign-notarize-macos.sh [--dry-run] [--out DIR] <App.app | image.dmg>

  --dry-run  ad-hoc sign and build a DMG, with no Apple account, notarization or stapling
  --out DIR  where the DMG is written (default: current directory)

Required env (not needed with --dry-run):
  APPLE_SIGNING_IDENTITY  "Developer ID Application: Name (TEAMID)" or its SHA-1
  APPLE_API_KEY           App Store Connect API key id
  APPLE_API_ISSUER        App Store Connect issuer id
  APPLE_API_KEY_PATH      path to the AuthKey .p8 file
Optional env:
  NOTARY_TIMEOUT          how long to wait per submission (default 30m)
USAGE
}

die() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

step() {
  printf '==> %s\n' "$*"
}

dry_run=0
out_dir=.
input=
while [ $# -gt 0 ]; do
  case $1 in
    --dry-run) dry_run=1 ;;
    --out)
      [ $# -ge 2 ] || die "--out needs a directory"
      out_dir=$2
      shift
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    -*) die "unknown option: $1" ;;
    *)
      [ -z "$input" ] || die "only one input is allowed"
      input=$1
      ;;
  esac
  shift
done

[ -n "$input" ] || {
  usage >&2
  exit 2
}
[ "$(uname -s)" = Darwin ] || die "this script only runs on macOS"

here=$(cd "$(dirname "$0")" && pwd)
entitlements=$here/entitlements.plist
plutil -lint -s "$entitlements" || die "invalid or missing $entitlements"

if [ "$dry_run" -eq 0 ]; then
  missing=
  for name in APPLE_SIGNING_IDENTITY APPLE_API_KEY APPLE_API_ISSUER APPLE_API_KEY_PATH; do
    [ -n "${!name:-}" ] || missing="$missing $name"
  done
  [ -z "$missing" ] || die "missing env:$missing (set them, or use --dry-run for an unnotarized ad-hoc build)"
  [ -r "$APPLE_API_KEY_PATH" ] || die "APPLE_API_KEY_PATH is not a readable file"
  security find-identity -v -p codesigning |
    grep -F -- "$APPLE_SIGNING_IDENTITY" |
    grep -F 'Developer ID Application:' >/dev/null ||
    die "APPLE_SIGNING_IDENTITY does not match a valid Developer ID Application identity in the keychain"
  xcrun --find notarytool >/dev/null 2>&1 || die "notarytool not found, install Xcode or its command line tools"
  xcrun --find stapler >/dev/null 2>&1 || die "stapler not found, install Xcode or its command line tools"
  identity=$APPLE_SIGNING_IDENTITY
  timestamp=--timestamp
else
  identity=-
  timestamp=--timestamp=none
fi

input=${input%/}
[ -e "$input" ] || die "input not found: $input"

work=$(mktemp -d "${TMPDIR:-/tmp}/lr-sign.XXXXXX")
mounted=
detach() {
  [ -n "$mounted" ] || return 0
  hdiutil detach "$mounted" -quiet || hdiutil detach "$mounted" -force -quiet
  mounted=
}
cleanup() {
  # Never delete the work dir while an image is still mounted inside it.
  if detach; then
    rm -rf "$work"
  else
    printf 'warning: could not detach %s, left %s in place\n' "$mounted" "$work" >&2
  fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

attach() {
  mkdir -p "$work/mnt"
  hdiutil attach "$1" -readonly -nobrowse -noautoopen -mountpoint "$work/mnt" </dev/null >/dev/null ||
    die "could not mount $1"
  mounted=$work/mnt
}

mkdir "$work/stage"
case $input in
  *.app)
    [ -d "$input" ] || die "not an app bundle: $input"
    app_name=$(basename "$(cd "$input" && pwd)")
    ditto "$input" "$work/stage/$app_name"
    ;;
  *.dmg)
    attach "$input"
    found=()
    for candidate in "$mounted"/*.app; do
      if [ -d "$candidate" ]; then found+=("$candidate"); fi
    done
    [ "${#found[@]}" -eq 1 ] || die "expected exactly one .app in the DMG, found ${#found[@]}"
    app_name=$(basename "${found[0]}")
    ditto "${found[0]}" "$work/stage/$app_name"
    detach || die "could not detach the input DMG"
    ;;
  *) die "input must be a .app or .dmg" ;;
esac
app=$work/stage/$app_name

info=$app/Contents/Info.plist
plist_value() {
  plutil -extract "$1" raw -o - "$info" 2>/dev/null || die "Info.plist has no $1"
}
executable=$(plist_value CFBundleExecutable)
version=$(plist_value CFBundleShortVersionString)
main_binary=$app/Contents/MacOS/$executable
[ -f "$main_binary" ] || die "main executable not found: Contents/MacOS/$executable"
bundled_cli=Contents/MacOS/levelrail-cli
[ -f "$app/$bundled_cli" ] || die "$bundled_cli not found, bundle with src-tauri/tauri.bundle.conf.json"
arch=$(lipo -archs "$main_binary" | tr ' ' '-')

volname=${app_name%.app}
dmg_name=${volname}_${version}_${arch}
[ "$dry_run" -eq 0 ] || dmg_name=${dmg_name}_adhoc
dmg_name=$dmg_name.dmg
mkdir -p "$out_dir"
out_dir=$(cd "$out_dir" && pwd)
[ ! -e "$out_dir/$dmg_name" ] || die "refusing to overwrite $out_dir/$dmg_name"

sign() {
  codesign --force --sign "$identity" "$timestamp" "$@"
}

step "signing $app_name"
xattr -cr "$app"
# Inside out: loose Mach-O files first, then nested bundles deepest first, then the app.
find "$app/Contents" -type f -print0 >"$work/files"
while IFS= read -r -d '' f; do
  [ "$f" != "$main_binary" ] || continue
  case $(file -b "$f") in
    *Mach-O*) sign --options runtime "$f" ;;
  esac
done <"$work/files"
find "$app/Contents" -depth -type d \( -name '*.framework' -o -name '*.xpc' -o -name '*.app' -o -name '*.appex' \) -print0 >"$work/bundles"
while IFS= read -r -d '' b; do
  sign --options runtime "$b"
done <"$work/bundles"
sign --options runtime --entitlements "$entitlements" "$app"

check_signature() {
  codesign -dvv "$1" >"$work/sig" 2>&1 || die "could not read the signature of $1"
  grep -Eq '^CodeDirectory .*flags=0x[0-9a-f]+\([^)]*runtime' "$work/sig" || die "hardened runtime flag is missing on $1"
  if [ "$dry_run" -eq 0 ]; then
    grep -q '^Authority=Developer ID Application:' "$work/sig" || die "$1 is not signed with a Developer ID Application certificate"
    grep -q '^Timestamp=' "$work/sig" || die "secure timestamp is missing on $1"
  fi
}

# --deep does not check the signing options of a nested binary, so the bundled CLI is read on its own.
verify_app() {
  codesign --verify --deep --strict --verbose=2 "$1" || die "codesign verification failed for $1"
  codesign --verify --strict --verbose=2 "$1/$bundled_cli" || die "codesign verification failed for the bundled CLI"
  check_signature "$1"
  check_signature "$1/$bundled_cli"
}
verify_app "$app"

notary() {
  xcrun notarytool "$@" --key "$APPLE_API_KEY_PATH" --key-id "$APPLE_API_KEY" --issuer "$APPLE_API_ISSUER"
}

# notarytool can exit 0 for a rejected upload, so the reported status decides.
notarize() {
  local result=$work/notary.json status id rc=0
  notary submit "$1" --wait --timeout "${NOTARY_TIMEOUT:-30m}" --output-format json >"$result" || rc=$?
  status=$(plutil -extract status raw -o - "$result" 2>/dev/null) || status=unknown
  if [ "$rc" -ne 0 ] || [ "$status" != Accepted ]; then
    cat "$result" >&2
    if id=$(plutil -extract id raw -o - "$result" 2>/dev/null); then
      notary log "$id" >&2 || true
    fi
    die "notarization failed (status: $status, exit: $rc)"
  fi
}

# The app gets its own ticket so it still opens offline after being copied out of the DMG.
if [ "$dry_run" -eq 0 ]; then
  step "notarizing the app"
  ditto -c -k --keepParent "$app" "$work/app.zip"
  notarize "$work/app.zip"
  xcrun stapler staple "$app"
  xcrun stapler validate "$app"
  spctl --assess --type execute --verbose=2 "$app" || die "Gatekeeper rejected the app"
fi

step "building $dmg_name"
ln -s /Applications "$work/stage/Applications"
dmg=$work/$dmg_name
hdiutil create -volname "$volname" -srcfolder "$work/stage" -fs HFS+ -format UDZO -quiet "$dmg"
sign "$dmg"
codesign --verify --strict --verbose=2 "$dmg" || die "codesign verification failed for the DMG"

if [ "$dry_run" -eq 0 ]; then
  step "notarizing the DMG"
  notarize "$dmg"
  xcrun stapler staple "$dmg"
  xcrun stapler validate "$dmg"
  spctl --assess --type open --context context:primary-signature --verbose=2 "$dmg" ||
    die "Gatekeeper rejected the DMG"
fi

step "verifying the app inside the DMG"
hdiutil verify -quiet "$dmg" || die "DMG checksum verification failed"
attach "$dmg"
verify_app "$mounted/$app_name"
if [ "$dry_run" -eq 0 ]; then
  xcrun stapler validate "$mounted/$app_name"
  spctl --assess --type execute --verbose=2 "$mounted/$app_name" || die "Gatekeeper rejected the packaged app"
fi
detach || die "could not detach the output DMG"

mv -n "$dmg" "$out_dir/$dmg_name"
if [ "$dry_run" -eq 0 ]; then
  step "done, signed and notarized: $out_dir/$dmg_name"
else
  step "dry run done, ad-hoc signed and NOT notarized (do not distribute): $out_dir/$dmg_name"
fi
