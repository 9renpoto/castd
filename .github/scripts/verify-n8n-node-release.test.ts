const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

const {
  extractTagVersion,
  verifyTagMatchesPackageVersion,
  verifyPackFiles,
  runCli,
} = require("./verify-n8n-node-release.ts");

const validPackJson = (paths: string[]): string =>
  JSON.stringify([
    {
      name: "n8n-nodes-castd",
      version: "0.1.0",
      files: paths.map((filePath) => ({ path: filePath })),
    },
  ]);

const REQUIRED_FILES = [
  "package.json",
  "README.md",
  "dist/index.js",
  "dist/index.d.ts",
  "dist/credentials/CastdApi.credentials.js",
  "dist/nodes/Castd/Castd.node.js",
];

test("extractTagVersion accepts valid n8n-nodes-castd semver tags", () => {
  assert.equal(extractTagVersion("n8n-nodes-castd/v0.1.0"), "0.1.0");
  assert.equal(extractTagVersion("n8n-nodes-castd/v12.34.56"), "12.34.56");
});

test("extractTagVersion rejects invalid tags", () => {
  const invalidTags: unknown[] = [
    "v0.1.0",
    "n8n-nodes-castd/0.1.0",
    "n8n-nodes-castd/v0.1.0-rc.1",
    "n8n-nodes-castd/v0.1.0+build.1",
    "n8n-nodes-castd/v01.0.0",
    "n8n-nodes-castd/v1.02.0",
    "n8n-nodes-castd/v1.0.03",
    "",
    null,
    undefined,
    123,
  ];
  for (const tag of invalidTags) {
    assert.throws(
      () => extractTagVersion(tag),
      /Invalid n8n-nodes-castd release tag/,
      `expected tag ${JSON.stringify(tag)} to be rejected`,
    );
  }
});

test("verifyTagMatchesPackageVersion succeeds when tag, name, and version match", () => {
  const result = verifyTagMatchesPackageVersion("n8n-nodes-castd/v0.1.0", {
    name: "n8n-nodes-castd",
    version: "0.1.0",
  });
  assert.deepEqual(result, { name: "n8n-nodes-castd", version: "0.1.0" });
});

test("verifyTagMatchesPackageVersion rejects version mismatch", () => {
  assert.throws(
    () =>
      verifyTagMatchesPackageVersion("n8n-nodes-castd/v0.2.0", {
        name: "n8n-nodes-castd",
        version: "0.1.0",
      }),
    /Version mismatch.*0\.2\.0.*0\.1\.0/,
  );
});

test("verifyTagMatchesPackageVersion rejects unexpected package name or missing version", () => {
  assert.throws(
    () =>
      verifyTagMatchesPackageVersion("n8n-nodes-castd/v0.1.0", {
        name: "other-package",
        version: "0.1.0",
      }),
    /Unexpected package name/,
  );
  assert.throws(
    () =>
      verifyTagMatchesPackageVersion("n8n-nodes-castd/v0.1.0", {
        name: "n8n-nodes-castd",
      }),
    /Missing package\.json version/,
  );
  assert.throws(
    () => verifyTagMatchesPackageVersion("n8n-nodes-castd/v0.1.0", null),
    /Invalid package\.json object/,
  );
});

test("verifyPackFiles accepts required files plus LICENSE and compiled dist files", () => {
  const paths = [
    ...REQUIRED_FILES,
    "LICENSE",
    "dist/client/castdClient.js",
    "dist/client/castdClient.d.ts",
    "dist/credentials/CastdApi.credentials.d.ts",
    "dist/nodes/Castd/Castd.node.d.ts",
  ];
  const result = verifyPackFiles(validPackJson(paths));
  assert.deepEqual(result, paths);
});

test("verifyPackFiles rejects unexpected files and test artifacts", () => {
  const unexpectedCases = [
    "src/index.ts",
    "test/integration/castd.integration.test.ts",
    "dist-test/index.test.js",
    "dist-integration/castd.integration.test.js",
    "coverage/lcov.info",
    ".octocov.yml",
    "tsconfig.json",
    "dist/index.test.js",
    "dist/index.test.d.ts",
    "dist/index.test.js.map",
    "dist/../src/index.ts",
    "dist/foo/../bar.js",
  ];
  for (const badFile of unexpectedCases) {
    assert.throws(
      () => verifyPackFiles(validPackJson([...REQUIRED_FILES, badFile])),
      /Unexpected file/,
      `expected ${badFile} to be rejected`,
    );
  }
});

test("verifyPackFiles rejects missing required files", () => {
  for (const required of REQUIRED_FILES) {
    const remaining = REQUIRED_FILES.filter((file) => file !== required);
    assert.throws(
      () => verifyPackFiles(validPackJson(remaining)),
      new RegExp(`Missing required file.*${required.replaceAll(".", "\\.")}`),
      `expected missing ${required} to be rejected`,
    );
  }
});

test("verifyPackFiles rejects malformed or empty pack JSON", () => {
  const malformedInputs = [
    "",
    "not json",
    "{}",
    "[]",
    JSON.stringify([{ files: [] }]),
    JSON.stringify([{}, {}]),
    JSON.stringify([{ files: "invalid" }]),
    JSON.stringify([{ files: [{}] }]),
    JSON.stringify([{ files: [{ path: "" }] }]),
  ];
  for (const input of malformedInputs) {
    assert.throws(
      () => verifyPackFiles(input),
      undefined,
      `expected malformed input ${input} to be rejected`,
    );
  }
});

test("runCli check-version validates package.json using RELEASE_TAG or GITHUB_REF_NAME", () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "castd-release-test-"));
  const pkgPath = path.join(tmpDir, "package.json");
  fs.writeFileSync(
    pkgPath,
    JSON.stringify({ name: "n8n-nodes-castd", version: "0.1.0" }),
  );

  try {
    assert.equal(
      runCli(["check-version", pkgPath], {
        RELEASE_TAG: "n8n-nodes-castd/v0.1.0",
      }),
      "Verified n8n-nodes-castd@0.1.0 matches tag n8n-nodes-castd/v0.1.0",
    );
    assert.equal(
      runCli(["check-version", pkgPath], {
        GITHUB_REF_NAME: "n8n-nodes-castd/v0.1.0",
      }),
      "Verified n8n-nodes-castd@0.1.0 matches tag n8n-nodes-castd/v0.1.0",
    );
    assert.throws(
      () =>
        runCli(["check-version", pkgPath], {
          RELEASE_TAG: "n8n-nodes-castd/v0.2.0",
        }),
      /Version mismatch/,
    );
    assert.throws(
      () =>
        runCli(["check-version"], { RELEASE_TAG: "n8n-nodes-castd/v0.1.0" }),
      /Usage:.*check-version/,
    );
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test("runCli check-pack validates stdin JSON and rejects unknown subcommands", () => {
  const packOutput = validPackJson(REQUIRED_FILES);
  assert.equal(
    runCli(["check-pack"], {}, packOutput),
    `Verified ${REQUIRED_FILES.length} publishable files`,
  );
  assert.throws(
    () =>
      runCli(
        ["check-pack"],
        {},
        validPackJson([...REQUIRED_FILES, "src/index.ts"]),
      ),
    /Unexpected file/,
  );
  assert.throws(() => runCli(["unknown-cmd"], {}), /Usage:/);
});

test("CLI subprocess exits 0 on valid input and non-zero on failure", () => {
  const scriptPath = path.join(__dirname, "verify-n8n-node-release.ts");
  const ok = spawnSync(process.execPath, [scriptPath, "check-pack"], {
    input: validPackJson(REQUIRED_FILES),
    encoding: "utf8",
  });
  assert.equal(ok.status, 0);
  assert.match(ok.stdout, /Verified 6 publishable files/);

  const fail = spawnSync(process.execPath, [scriptPath, "check-pack"], {
    input: validPackJson([...REQUIRED_FILES, "src/index.ts"]),
    encoding: "utf8",
  });
  assert.notEqual(fail.status, 0);
  assert.match(fail.stderr, /Unexpected file/);
});
