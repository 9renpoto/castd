const SEMVER_PATTERN = /^v?(\d+)\.(\d+)\.(\d+)$/;

function bumpSemver(previousTag, level) {
  const normalized = (previousTag ?? "").trim();
  let major = 0;
  let minor = 0;
  let patch = 0;

  if (normalized !== "") {
    const match = SEMVER_PATTERN.exec(normalized);
    if (!match) {
      throw new Error(`Invalid SemVer tag: ${previousTag}`);
    }
    major = Number(match[1]);
    minor = Number(match[2]);
    patch = Number(match[3]);
  }

  switch (level) {
    case "major":
      return `${major + 1}.0.0`;
    case "minor":
      return `${major}.${minor + 1}.0`;
    case "patch":
      return `${major}.${minor}.${patch + 1}`;
    default:
      throw new Error(`Invalid bump level: ${level}`);
  }
}

function buildReleaseNotesParams({
  owner,
  repo,
  newVersion,
  previousTag,
  targetCommitish = "main",
}) {
  const params = {
    owner,
    repo,
    tag_name: `v${newVersion}`,
    target_commitish: targetCommitish,
  };

  const prev = (previousTag ?? "").trim();
  if (prev !== "") {
    params.previous_tag_name = prev;
  }

  return params;
}

function prependChangelog(existingContent, { newVersion, date, notes }) {
  const trimmedNotes = (notes ?? "").trim();
  const entry = `## v${newVersion} (${date})\n\n${trimmedNotes}`;
  const trimmedExisting = (existingContent ?? "").trim();

  if (trimmedExisting === "") {
    return `${entry}\n`;
  }

  return `${entry}\n\n${trimmedExisting}\n`;
}

module.exports = {
  bumpSemver,
  buildReleaseNotesParams,
  prependChangelog,
};
