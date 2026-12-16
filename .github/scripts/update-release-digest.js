const START_MARKER = "<!-- castd-oci-digest:start -->";
const END_MARKER = "<!-- castd-oci-digest:end -->";
const DIGEST_PATTERN = /^sha256:[0-9a-f]{64}$/;

function formatDigestSection({ image, digest, tags = [], platforms = [] }) {
  if (!DIGEST_PATTERN.test(digest)) {
    throw new Error(`Invalid OCI digest: ${digest}`);
  }

  const normalizedTags = Array.isArray(tags)
    ? tags.map((tag) => tag.trim()).filter(Boolean)
    : String(tags)
        .split(/\r?\n/)
        .map((tag) => tag.trim())
        .filter(Boolean);

  const lines = [
    START_MARKER,
    "### Container Image",
    "",
    `- **Digest:** \`${image}@${digest}\``,
    `- **Platforms:** ${platforms.join(", ")}`,
  ];

  if (normalizedTags.length > 0) {
    lines.push(
      `- **Tags:** ${normalizedTags.map((tag) => `\`${tag}\``).join(", ")}`,
    );
  }

  lines.push(END_MARKER);
  return lines.join("\n");
}

function upsertReleaseDigestSection(existingBody, section) {
  const body = (existingBody ?? "").trim();
  if (!body) {
    return section;
  }

  const startIdx = body.indexOf(START_MARKER);
  const endIdx = body.indexOf(END_MARKER);
  if (startIdx !== -1 && endIdx !== -1 && endIdx >= startIdx) {
    const before = body.slice(0, startIdx).trimEnd();
    const after = body.slice(endIdx + END_MARKER.length).trimStart();
    return [before, section, after].filter(Boolean).join("\n\n");
  }

  return `${body}\n\n${section}`;
}

module.exports = {
  formatDigestSection,
  upsertReleaseDigestSection,
};
