const EXCLUDED_LABEL = "ignore-for-release";
const EXCLUDED_AUTHOR = "octocat";

interface Label {
  name: string;
}

interface PullRequest {
  merge_commit_sha: string | null;
  merged_at: string | null;
  user?: { login: string } | null;
  labels: Label[];
}

type ReleaseBump = "major" | "minor" | "patch" | null;

function determineReleaseBump(
  pullRequests: PullRequest[],
  releaseCommitShas: Set<string>,
): ReleaseBump {
  const includedPullRequests = pullRequests.filter((pullRequest) => {
    if (
      !pullRequest.merged_at ||
      !pullRequest.merge_commit_sha ||
      !releaseCommitShas.has(pullRequest.merge_commit_sha)
    ) {
      return false;
    }

    if (pullRequest.user?.login === EXCLUDED_AUTHOR) {
      return false;
    }

    return !pullRequest.labels.some((label) => label.name === EXCLUDED_LABEL);
  });

  if (includedPullRequests.length === 0) {
    return null;
  }

  const labels = new Set(
    includedPullRequests.flatMap((pullRequest) =>
      pullRequest.labels.map((label) => label.name),
    ),
  );

  if (labels.has("Type: Breaking Change")) {
    return "major";
  }

  if (labels.has("Type: Feature") || labels.has("enhancement")) {
    return "minor";
  }

  return "patch";
}

module.exports = { determineReleaseBump };
