import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { test } from "node:test";
import { Castd, PACKAGE_NAME } from "./index";

test("exports expected package name", () => {
  assert.equal(PACKAGE_NAME, "n8n-nodes-castd");
});

test("package.json defines required n8n community node metadata", () => {
  const pkgPath = resolve(__dirname, "..", "package.json");
  const pkg = JSON.parse(readFileSync(pkgPath, "utf8")) as {
    name: string;
    keywords?: string[];
    files?: string[];
    engines?: {
      node?: string;
    };
    peerDependencies?: Record<string, string>;
    n8n?: {
      n8nNodesApiVersion?: number;
      credentials?: string[];
      nodes?: string[];
    };
  };

  assert.equal(pkg.name, "n8n-nodes-castd");
  assert.ok(pkg.keywords?.includes("n8n-community-node-package"));
  assert.equal(pkg.engines?.node, ">=26.0.0");
  assert.equal(pkg.n8n?.n8nNodesApiVersion, 1);
  assert.ok(pkg.peerDependencies && "n8n-workflow" in pkg.peerDependencies);
  assert.ok(pkg.files?.includes("dist"));
  assert.ok(
    pkg.n8n?.credentials?.includes("dist/credentials/CastdApi.credentials.js"),
  );
  for (const credEntry of pkg.n8n?.credentials ?? []) {
    assert.ok(
      existsSync(resolve(__dirname, "..", credEntry)),
      `expected built credential entrypoint to exist: ${credEntry}`,
    );
  }
  assert.ok(pkg.n8n?.nodes?.includes("dist/nodes/Castd/Castd.node.js"));
  for (const nodeEntry of pkg.n8n?.nodes ?? []) {
    assert.ok(
      existsSync(resolve(__dirname, "..", nodeEntry)),
      `expected built node entrypoint to exist: ${nodeEntry}`,
    );
  }
});

test("exports Castd node class", () => {
  const node = new Castd();
  assert.equal(node.description.name, "castd");
});

test("package.json configures coverage cleanup and LCOV reporting", () => {
  const pkgPath = resolve(__dirname, "..", "package.json");
  const pkg = JSON.parse(readFileSync(pkgPath, "utf8")) as {
    scripts?: Record<string, string>;
  };

  const clean = pkg.scripts?.clean ?? "";
  assert.ok(clean.includes("coverage"));

  const testCoverage = pkg.scripts?.["test:coverage"] ?? "";
  assert.ok(testCoverage.includes("--experimental-test-coverage"));
  assert.ok(
    testCoverage.includes('--test-coverage-exclude="dist-test/**/*.test.js"'),
  );
  assert.ok(testCoverage.includes("--test-reporter=lcov"));
  assert.ok(
    testCoverage.includes("--test-reporter-destination=coverage/lcov.info"),
  );
});

test(".octocov.yml configures monorepo package coverage and badge", () => {
  const configPath = resolve(__dirname, "..", ".octocov.yml");
  const config = readFileSync(configPath, "utf8");

  assert.ok(!config.includes("\t"), ".octocov.yml must not contain tabs");
  assert.match(
    config,
    /^repository:\s*9renpoto\/castd\/packages\/n8n-nodes-castd$/m,
  );
  assert.match(config, /^\s*-\s*coverage\/lcov\.info$/m);
  assert.match(config, /^\s*path:\s*coverage\/badge\.svg$/m);
  assert.match(config, /^\s*label:\s*n8n-nodes-castd coverage$/m);
  assert.match(
    config,
    /^diff:\n\s+datastores:\n\s+-\s+artifact:\/\/\$\{GITHUB_REPOSITORY\}$/m,
  );
  assert.match(config, /^summary:\n\s+if:\s*true$/m);
  assert.match(
    config,
    /^report:\n\s+if:\s*"github\.event_name != 'pull_request' \|\| github\.event\?\.pull_request\?\.head\?\.repo\?\.full_name == env\.GITHUB_REPOSITORY"\n\s+datastores:\n\s+-\s+artifact:\/\/\$\{GITHUB_REPOSITORY\}$/m,
  );
  assert.doesNotMatch(config, /^viewer:/m);
});
