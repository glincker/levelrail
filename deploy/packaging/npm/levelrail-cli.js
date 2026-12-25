#!/usr/bin/env node
"use strict";

const { spawnSync } = require("node:child_process");
const path = require("node:path");

const OS = { linux: "linux", darwin: "darwin", win32: "windows" };
const ARCH = { x64: "amd64", arm64: "arm64" };

function binaryPath() {
  if (process.env.LEVELRAIL_CLI_BINARY) return process.env.LEVELRAIL_CLI_BINARY;
  const os = OS[process.platform];
  const arch = ARCH[process.arch];
  if (!os || !arch) {
    throw new Error(
      `levelrail-cli has no build for ${process.platform}/${process.arch}`,
    );
  }
  const pkg = `levelrail-cli-${os}-${arch}`;
  const file =
    process.platform === "win32" ? "levelrail-cli.exe" : "levelrail-cli";
  try {
    return require.resolve(`${pkg}/bin/${file}`);
  } catch {
    throw new Error(
      `the ${pkg} package is missing. Reinstall without --omit=optional, or use the install script: https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh`,
    );
  }
}

let bin;
try {
  bin = binaryPath();
} catch (err) {
  console.error(`levelrail-cli: ${err.message}`);
  process.exit(1);
}

// The binary names itself after argv0, so pass on which of the two names was typed.
const invoked = path.basename(process.argv[1] || "").replace(/\.js$/, "");

const result = spawnSync(bin, process.argv.slice(2), {
  argv0: invoked === "lrail" ? "lrail" : "levelrail-cli",
  stdio: "inherit",
  env: { ...process.env, LEVELRAIL_CLI_INSTALL_METHOD: "npm" },
});
if (result.error) {
  console.error(`levelrail-cli: ${result.error.message}`);
  process.exit(1);
}
process.exit(result.status === null ? 1 : result.status);
