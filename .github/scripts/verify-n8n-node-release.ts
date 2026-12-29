const fs = require("node:fs");

const PACKAGE_NAME = "n8n-nodes-castd";
const TAG_PATTERN =
  /^n8n-nodes-castd\/v((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*))$/;
const ALLOWED_ROOT_FILES = new Set(["package.json", "README.md", "LICENSE"]);
const REQUIRED_PACK_FILES = [
  "package.json",
  "README.md",
  "dist/index.js",
  "dist/index.d.ts",
  "dist/credentials/CastdApi.credentials.js",
  "dist/nodes/Castd/Castd.node.js",
];
const TEST_ARTIFACT_PATTERN = /\.test\.(?:[cm]?js|d\.[cm]?ts|ts)(?:\.map)?$/;

interface PackageJson {
  name?: unknown;
  version?: unknown;
}

interface VerifiedPackage {
  name: string;
  version: string;
}

interface PackFileEntry {
  path?: unknown;
}

interface PackResult {
  files?: unknown;
}

function extractTagVersion(tag: unknown): string {
  if (typeof tag !== "string") {
    throw new Error(`Invalid n8n-nodes-castd release tag: ${String(tag)}`);
  }
  const match = TAG_PATTERN.exec(tag);
  if (!match) {
    throw new Error(
      `Invalid n8n-nodes-castd release tag "${tag}". Expected format: ${PACKAGE_NAME}/vX.Y.Z`,
    );
  }
  return match[1];
}

function verifyTagMatchesPackageVersion(
  tag: unknown,
  pkg: PackageJson | null | undefined,
): VerifiedPackage {
  const tagVersion = extractTagVersion(tag);
  if (!pkg || typeof pkg !== "object" || Array.isArray(pkg)) {
    throw new Error("Invalid package.json object");
  }
  if (pkg.name !== PACKAGE_NAME) {
    throw new Error(
      `Unexpected package name "${String(pkg.name)}". Expected "${PACKAGE_NAME}"`,
    );
  }
  if (typeof pkg.version !== "string" || pkg.version.length === 0) {
    throw new Error("Missing package.json version");
  }
  if (pkg.version !== tagVersion) {
    throw new Error(
      `Version mismatch: tag "${tag}" expects ${tagVersion}, but package.json has ${pkg.version}`,
    );
  }
  return { name: pkg.name, version: pkg.version };
}

function isAllowedPackPath(filePath: string): boolean {
  if (ALLOWED_ROOT_FILES.has(filePath)) {
    return true;
  }
  if (!filePath.startsWith("dist/")) {
    return false;
  }
  const segments = filePath.split("/");
  if (segments.includes("..")) {
    return false;
  }
  return !TEST_ARTIFACT_PATTERN.test(filePath);
}

function verifyPackFiles(packJson: string): string[] {
  const parsed: unknown = JSON.parse(packJson);
  if (!Array.isArray(parsed) || parsed.length !== 1) {
    throw new Error(
      "Expected npm pack --dry-run --json output to be a single-element array",
    );
  }
  const files = (parsed[0] as PackResult | undefined)?.files;
  if (!Array.isArray(files) || files.length === 0) {
    throw new Error(
      "Expected npm pack --dry-run --json output to contain a non-empty files array",
    );
  }

  const paths = files.map((entry: PackFileEntry | null | undefined) => {
    if (!entry || typeof entry.path !== "string" || entry.path.length === 0) {
      throw new Error("Invalid file entry in npm pack --dry-run --json output");
    }
    return entry.path;
  });

  const unexpected = paths.filter((filePath) => !isAllowedPackPath(filePath));
  if (unexpected.length > 0) {
    throw new Error(
      `Unexpected file(s) in publishable tarball: ${unexpected.join(", ")}`,
    );
  }

  const pathSet = new Set(paths);
  for (const required of REQUIRED_PACK_FILES) {
    if (!pathSet.has(required)) {
      throw new Error(
        `Missing required file in publishable tarball: ${required}`,
      );
    }
  }

  return paths;
}

function runCli(
  args: string[],
  env: Record<string, string | undefined> = {},
  stdinText?: string,
): string {
  const [command, targetPath] = args;
  if (command === "check-version") {
    if (!targetPath) {
      throw new Error(
        "Usage: verify-n8n-node-release.ts check-version <package.json>",
      );
    }
    const tag = env.RELEASE_TAG ?? env.GITHUB_REF_NAME;
    const pkg = JSON.parse(fs.readFileSync(targetPath, "utf8")) as PackageJson;
    const verified = verifyTagMatchesPackageVersion(tag, pkg);
    return `Verified ${verified.name}@${verified.version} matches tag ${tag}`;
  }

  if (command === "check-pack") {
    const raw = stdinText ?? fs.readFileSync(0, "utf8");
    const verifiedPaths = verifyPackFiles(raw);
    return `Verified ${verifiedPaths.length} publishable files`;
  }

  throw new Error(
    "Usage: verify-n8n-node-release.ts <check-version <package.json> | check-pack>",
  );
}

if (require.main === module) {
  try {
    console.log(runCli(process.argv.slice(2), process.env));
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exit(1);
  }
}

module.exports = {
  extractTagVersion,
  verifyTagMatchesPackageVersion,
  verifyPackFiles,
  runCli,
};
