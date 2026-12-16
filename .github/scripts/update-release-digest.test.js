const test = require("node:test");
const assert = require("node:assert/strict");
const {
  formatDigestSection,
  upsertReleaseDigestSection,
} = require("./update-release-digest");

const SAMPLE_DIGEST =
  "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

test("formatDigestSection renders marker-bounded immutable OCI digest block", () => {
  const section = formatDigestSection({
    image: "ghcr.io/9renpoto/castd",
    digest: SAMPLE_DIGEST,
    tags: [
      "ghcr.io/9renpoto/castd:v0.1.0",
      "ghcr.io/9renpoto/castd:v0.1",
      "ghcr.io/9renpoto/castd:v0",
      "ghcr.io/9renpoto/castd:latest",
    ],
    platforms: ["linux/amd64", "linux/arm64"],
  });

  assert.match(section, /^<!-- castd-oci-digest:start -->/);
  assert.match(section, /<!-- castd-oci-digest:end -->$/);
  assert.match(
    section,
    new RegExp(`ghcr\\.io/9renpoto/castd@${SAMPLE_DIGEST}`),
  );
  assert.match(section, /linux\/amd64, linux\/arm64/);
  assert.match(section, /`ghcr\.io\/9renpoto\/castd:v0\.1\.0`/);
  assert.match(section, /`ghcr\.io\/9renpoto\/castd:latest`/);
});

test("formatDigestSection accepts newline-separated tags from metadata-action", () => {
  const section = formatDigestSection({
    image: "ghcr.io/9renpoto/castd",
    digest: SAMPLE_DIGEST,
    tags: "ghcr.io/9renpoto/castd:v0.1.0\nghcr.io/9renpoto/castd:latest\n",
    platforms: ["linux/amd64", "linux/arm64"],
  });

  assert.match(
    section,
    /`ghcr\.io\/9renpoto\/castd:v0\.1\.0`, `ghcr\.io\/9renpoto\/castd:latest`/,
  );
});

test("formatDigestSection rejects invalid digest formats", () => {
  assert.throws(
    () =>
      formatDigestSection({
        image: "ghcr.io/9renpoto/castd",
        digest: "not-a-digest",
        tags: [],
        platforms: ["linux/amd64"],
      }),
    /Invalid OCI digest/,
  );
});

test("upsertReleaseDigestSection appends cleanly to an existing release body", () => {
  const section = formatDigestSection({
    image: "ghcr.io/9renpoto/castd",
    digest: SAMPLE_DIGEST,
    tags: ["ghcr.io/9renpoto/castd:v0.1.0"],
    platforms: ["linux/amd64", "linux/arm64"],
  });

  const updated = upsertReleaseDigestSection(
    "## What's Changed\n- Initial release",
    section,
  );
  assert.match(
    updated,
    /^## What's Changed\n- Initial release\n\n<!-- castd-oci-digest:start -->/,
  );
  assert.match(updated, /<!-- castd-oci-digest:end -->$/);
});

test("upsertReleaseDigestSection handles empty, null, or undefined body without leading blank lines", () => {
  const section = formatDigestSection({
    image: "ghcr.io/9renpoto/castd",
    digest: SAMPLE_DIGEST,
    tags: ["ghcr.io/9renpoto/castd:v0.1.0"],
    platforms: ["linux/amd64", "linux/arm64"],
  });

  for (const emptyBody of ["", "   \n", null, undefined]) {
    assert.equal(upsertReleaseDigestSection(emptyBody, section), section);
  }
});

test("upsertReleaseDigestSection replaces an existing marker-bounded section idempotently", () => {
  const oldDigest =
    "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
  const oldSection = formatDigestSection({
    image: "ghcr.io/9renpoto/castd",
    digest: oldDigest,
    tags: ["ghcr.io/9renpoto/castd:v0.1.0"],
    platforms: ["linux/amd64", "linux/arm64"],
  });
  const newSection = formatDigestSection({
    image: "ghcr.io/9renpoto/castd",
    digest: SAMPLE_DIGEST,
    tags: ["ghcr.io/9renpoto/castd:v0.1.0", "ghcr.io/9renpoto/castd:latest"],
    platforms: ["linux/amd64", "linux/arm64"],
  });

  const initialBody = `## Release Notes\n\n${oldSection}\n\n## Footer`;
  const updated = upsertReleaseDigestSection(initialBody, newSection);

  assert.equal(updated.match(/<!-- castd-oci-digest:start -->/g)?.length, 1);
  assert.equal(updated.match(/<!-- castd-oci-digest:end -->/g)?.length, 1);
  assert.doesNotMatch(updated, new RegExp(oldDigest));
  assert.match(updated, new RegExp(SAMPLE_DIGEST));
  assert.match(updated, /^## Release Notes\n\n<!-- castd-oci-digest:start -->/);
  assert.match(updated, /<!-- castd-oci-digest:end -->\n\n## Footer$/);
});
