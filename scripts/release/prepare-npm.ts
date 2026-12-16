#!/usr/bin/env bun
/**
 * scripts/release/prepare-npm.ts
 *
 * Requirement:
 *   Hydrate the multi-platform npm distribution workspace (`npm-workspace/`)
 *   from GoReleaser v2 build artifacts prior to publishing `@zshireki/*` and
 *   `zshireki`.
 *
 * Definition:
 *   - Generates `npm-workspace/platforms/<pkg-suffix>/` for all 4 supported
 *     targets (`darwin-arm64`, `darwin-x64`, `linux-arm64`, `linux-x64`) from
 *     `npm-workspace/platform-template/`.
 *   - Copies each static Go binary into `bin/zshireki` (`chmod 0755`).
 *   - Syncs `npm-workspace/zshireki/package.json` version and exact
 *     `optionalDependencies` versions, and copies `README.md`, `LICENSE`, and
 *     `plugin/zshireki.plugin.zsh`.
 *
 * Usage:
 *   bun scripts/release/prepare-npm.ts --version <semver> --dist <goreleaser-dist-dir>
 */

import { chmod, copyFile, mkdir, readdir, readFile, rm, stat, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

interface PlatformSpec {
  pkgSuffix: string;
  os: "darwin" | "linux";
  cpu: "arm64" | "x64";
  goos: "darwin" | "linux";
  goarch: "arm64" | "amd64";
}

const PLATFORMS: readonly PlatformSpec[] = [
  { pkgSuffix: "darwin-arm64", os: "darwin", cpu: "arm64", goos: "darwin", goarch: "arm64" },
  { pkgSuffix: "darwin-x64", os: "darwin", cpu: "x64", goos: "darwin", goarch: "amd64" },
  { pkgSuffix: "linux-arm64", os: "linux", cpu: "arm64", goos: "linux", goarch: "arm64" },
  { pkgSuffix: "linux-x64", os: "linux", cpu: "x64", goos: "linux", goarch: "amd64" },
];

function usage(): never {
  console.error(
    "Usage: bun scripts/release/prepare-npm.ts --version <semver> --dist <goreleaser-dist-dir>",
  );
  process.exit(1);
}

function parseArgs(argv: string[]): { version: string; distDir: string } {
  let version = "";
  let distDir = "";

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--version" && i + 1 < argv.length) {
      version = argv[++i] ?? "";
    } else if (arg?.startsWith("--version=")) {
      version = arg.slice("--version=".length);
    } else if (arg === "--dist" && i + 1 < argv.length) {
      distDir = argv[++i] ?? "";
    } else if (arg?.startsWith("--dist=")) {
      distDir = arg.slice("--dist=".length);
    } else if (arg === "-h" || arg === "--help") {
      usage();
    } else {
      console.error(`Unknown argument: ${arg}`);
      usage();
    }
  }

  version = version.replace(/^v/, "").trim();
  if (!version) {
    console.error("Error: --version is required");
    usage();
  }
  if (!distDir) {
    console.error("Error: --dist is required");
    usage();
  }

  return { version, distDir: resolve(distDir) };
}

function renderTemplate(template: string, vars: Record<string, string>): string {
  let output = template;
  for (const [key, value] of Object.entries(vars)) {
    output = output.replaceAll(`{{${key}}}`, value);
  }
  return output;
}

async function isRegularFile(path: string): Promise<boolean> {
  try {
    const info = await stat(path);
    return info.isFile();
  } catch {
    return false;
  }
}

// Locate the compiled static binary for <goos>/<goarch> under GoReleaser's dist
// directory. Supports GoReleaser v2 directory naming (`zshireki_<goos>_<goarch>*/zshireki`,
// including GOAMD64/GOARM64 suffixes like `_v1` and `_v8.0`) as well as flat
// `zshireki-<goos>-<goarch>`.
async function resolveBinaryPath(distDir: string, spec: PlatformSpec): Promise<string> {
  const entries = await readdir(distDir, { withFileTypes: true });
  const exactPrefix = `zshireki_${spec.goos}_${spec.goarch}`;
  const matches: string[] = [];

  for (const entry of entries) {
    if (!entry.isDirectory()) {
      continue;
    }
    if (entry.name === exactPrefix || entry.name.startsWith(`${exactPrefix}_`)) {
      const candidate = join(distDir, entry.name, "zshireki");
      if (await isRegularFile(candidate)) {
        matches.push(candidate);
      }
    }
  }

  if (matches.length === 1 && matches[0]) {
    return matches[0];
  }

  if (matches.length > 1) {
    throw new Error(
      `Multiple binaries matched ${spec.goos}/${spec.goarch} in ${distDir}: ${matches.join(", ")}`,
    );
  }

  const flatFallback = join(distDir, `zshireki-${spec.goos}-${spec.goarch}`);
  if (await isRegularFile(flatFallback)) {
    return flatFallback;
  }

  throw new Error(
    `Could not locate binary for ${spec.goos}/${spec.goarch} under ${distDir} (expected ${exactPrefix}*/zshireki)`,
  );
}

async function main(): Promise<void> {
  const { version, distDir } = parseArgs(process.argv.slice(2));

  const scriptDir = dirname(fileURLToPath(import.meta.url));
  const repoRoot = resolve(scriptDir, "..", "..");
  const npmWorkspace = join(repoRoot, "npm-workspace");
  const templateDir = join(npmWorkspace, "platform-template");
  const platformsDir = join(npmWorkspace, "platforms");
  const mainPkgDir = join(npmWorkspace, "zshireki");

  const pkgJsonTemplate = await readFile(join(templateDir, "package.json.tmpl"), "utf8");
  const readmeTemplate = await readFile(join(templateDir, "README.md.tmpl"), "utf8");

  await rm(platformsDir, { recursive: true, force: true });
  await mkdir(platformsDir, { recursive: true });

  console.log(`==> Preparing npm packages for zshireki v${version} from ${distDir}`);

  for (const spec of PLATFORMS) {
    const srcBinary = await resolveBinaryPath(distDir, spec);
    const targetDir = join(platformsDir, spec.pkgSuffix);
    const targetBinDir = join(targetDir, "bin");
    const targetBinary = join(targetBinDir, "zshireki");

    await mkdir(targetBinDir, { recursive: true });
    await copyFile(srcBinary, targetBinary);
    await chmod(targetBinary, 0o755);

    const vars: Record<string, string> = {
      VERSION: version,
      OS: spec.os,
      CPU: spec.cpu,
      PKG_SUFFIX: spec.pkgSuffix,
    };

    await writeFile(join(targetDir, "package.json"), renderTemplate(pkgJsonTemplate, vars), "utf8");
    await writeFile(join(targetDir, "README.md"), renderTemplate(readmeTemplate, vars), "utf8");
    await copyFile(join(repoRoot, "LICENSE"), join(targetDir, "LICENSE"));

    const binaryInfo = await stat(targetBinary);
    console.log(
      `    @zshireki/${spec.pkgSuffix}@${version} <- ${srcBinary} (${binaryInfo.size} bytes)`,
    );
  }

  const mainPkgJsonPath = join(mainPkgDir, "package.json");
  const mainPkg = JSON.parse(await readFile(mainPkgJsonPath, "utf8")) as {
    version: string;
    optionalDependencies?: Record<string, string>;
    [key: string]: unknown;
  };

  mainPkg.version = version;
  const optDeps: Record<string, string> = {};
  for (const spec of PLATFORMS) {
    optDeps[`@zshireki/${spec.pkgSuffix}`] = version;
  }
  mainPkg.optionalDependencies = optDeps;

  await writeFile(mainPkgJsonPath, `${JSON.stringify(mainPkg, null, 2)}\n`, "utf8");

  await mkdir(join(mainPkgDir, "plugin"), { recursive: true });
  await copyFile(join(repoRoot, "README.md"), join(mainPkgDir, "README.md"));
  await copyFile(join(repoRoot, "LICENSE"), join(mainPkgDir, "LICENSE"));
  await copyFile(
    join(repoRoot, "plugin", "zshireki.plugin.zsh"),
    join(mainPkgDir, "plugin", "zshireki.plugin.zsh"),
  );
  await chmod(join(mainPkgDir, "bin", "zshireki"), 0o755);
  await chmod(join(mainPkgDir, "scripts", "postinstall.sh"), 0o755);
  await chmod(join(mainPkgDir, "scripts", "preuninstall.sh"), 0o755);

  console.log(`==> Updated zshireki@${version} and synced README.md, LICENSE, and Zsh plugin`);
}

await main();
