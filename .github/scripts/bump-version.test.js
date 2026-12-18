const test = require("node:test");
const assert = require("node:assert/strict");
const {
  bumpSemver,
  buildReleaseNotesParams,
  prependChangelog,
} = require("./bump-version");

test("bumpSemver bumps from 0.0.0 when no previous tag exists", () => {
  for (const empty of [null, undefined, "", "   "]) {
    assert.equal(bumpSemver(empty, "patch"), "0.0.1");
    assert.equal(bumpSemver(empty, "minor"), "0.1.0");
    assert.equal(bumpSemver(empty, "major"), "1.0.0");
  }
});

test("bumpSemver bumps existing tags with or without a v prefix", () => {
  assert.equal(bumpSemver("v0.1.0", "patch"), "0.1.1");
  assert.equal(bumpSemver("0.1.0", "minor"), "0.2.0");
  assert.equal(bumpSemver("v0.1.0", "major"), "1.0.0");
  assert.equal(bumpSemver("v1.2.3", "patch"), "1.2.4");
  assert.equal(bumpSemver("v1.2.3", "minor"), "1.3.0");
  assert.equal(bumpSemver("v1.2.3", "major"), "2.0.0");
});

test("bumpSemver rejects invalid tags and bump levels", () => {
  assert.throws(
    () => bumpSemver("not-a-version", "patch"),
    /Invalid SemVer tag/,
  );
  assert.throws(() => bumpSemver("v1.2.3", "pre"), /Invalid bump level/);
});

test("buildReleaseNotesParams omits previous_tag_name when previousTag is empty", () => {
  const params = buildReleaseNotesParams({
    owner: "9renpoto",
    repo: "castd",
    newVersion: "0.1.0",
    previousTag: "",
    targetCommitish: "main",
  });

  assert.deepEqual(params, {
    owner: "9renpoto",
    repo: "castd",
    tag_name: "v0.1.0",
    target_commitish: "main",
  });
  assert.equal("previous_tag_name" in params, false);
});

test("buildReleaseNotesParams includes previous_tag_name when previousTag is provided", () => {
  const params = buildReleaseNotesParams({
    owner: "9renpoto",
    repo: "castd",
    newVersion: "0.1.1",
    previousTag: "v0.1.0",
    targetCommitish: "main",
  });

  assert.deepEqual(params, {
    owner: "9renpoto",
    repo: "castd",
    tag_name: "v0.1.1",
    target_commitish: "main",
    previous_tag_name: "v0.1.0",
  });
});

test("prependChangelog formats cleanly when existing content is empty", () => {
  const result = prependChangelog("", {
    newVersion: "0.1.0",
    date: "2026-12-19",
    notes: "## What's Changed\n- Initial release",
  });

  assert.equal(
    result,
    "## v0.1.0 (2026-12-19)\n\n## What's Changed\n- Initial release\n",
  );
});

test("prependChangelog prepends with a blank line separator and preserves existing entries", () => {
  const existing =
    "## v0.1.0 (2026-12-19)\n\n## What's Changed\n- Initial release\n";
  const result = prependChangelog(existing, {
    newVersion: "0.1.1",
    date: "2026-12-26",
    notes: "## What's Changed\n- Bug fix\n",
  });

  assert.equal(
    result,
    "## v0.1.1 (2026-12-26)\n\n## What's Changed\n- Bug fix\n\n## v0.1.0 (2026-12-19)\n\n## What's Changed\n- Initial release\n",
  );
});
