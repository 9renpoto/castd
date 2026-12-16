#!/usr/bin/env bash
set -euo pipefail

IMAGE="${1:-castd:smoke}"
CONTAINER_NAME="castd-smoke-$$"
WORK_DIR="$(mktemp -d)"
DATA_DIR="${WORK_DIR}/data"
SAMPLE_MP3="${WORK_DIR}/sample.mp3"
FRAME_FILE="${WORK_DIR}/frame.bin"
API_TOKEN="smoke-$(date +%s)-$$"

cleanup() {
  local exit_code=$?
  if [ "${exit_code}" -ne 0 ]; then
    echo "Smoke test failed; container logs:" >&2
    docker logs "${CONTAINER_NAME}" >&2 || true
  fi
  docker rm -f "${CONTAINER_NAME}" >/dev/null 2>&1 || true
  # UID 65532 creates 0755 subdirectories under DATA_DIR on Linux bind mounts.
  rm -rf "${WORK_DIR}" 2>/dev/null || true
  exit "${exit_code}"
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

assert_contains() {
  local haystack="$1"
  local needle="$2"
  local label="$3"
  if [[ "${haystack}" != *"${needle}"* ]]; then
    fail "${label}: expected to contain ${needle}, got: ${haystack}"
  fi
}

assert_file_contains() {
  local file="$1"
  local needle="$2"
  if ! grep -Fq -- "${needle}" "${file}"; then
    fail "${file}: expected to contain ${needle}"
  fi
}

assert_file_not_contains() {
  local file="$1"
  local needle="$2"
  if grep -Fq -- "${needle}" "${file}"; then
    fail "${file}: expected not to contain ${needle}"
  fi
}

# 1. Verify --version under strict read-only non-root container constraints.
version_output="$(docker run --rm \
  --read-only \
  --user 65532:65532 \
  --cap-drop=ALL \
  --security-opt no-new-privileges \
  "${IMAGE}" --version)"
if [[ "${version_output}" != castd\ * ]]; then
  fail "--version output did not start with 'castd ': ${version_output}"
fi
echo "Verified --version output: ${version_output}"

# 2. Prepare writable /data directory and a minimal valid 3-second MP3 (115 frames at 128kbps, 44100Hz).
mkdir -p "${DATA_DIR}"
chmod 0777 "${DATA_DIR}"

{
  printf '\xff\xfb\x90\x00'
  dd if=/dev/zero bs=413 count=1 2>/dev/null
} > "${FRAME_FILE}"

: > "${SAMPLE_MP3}"
for _ in $(seq 1 115); do
  cat "${FRAME_FILE}" >> "${SAMPLE_MP3}"
done

# 3. Start castd container with read-only rootfs, non-root user, dropped capabilities, and only /data writable.
docker run -d \
  --name "${CONTAINER_NAME}" \
  --read-only \
  --user 65532:65532 \
  --cap-drop=ALL \
  --security-opt no-new-privileges \
  -p 127.0.0.1::8080 \
  -v "${DATA_DIR}:/data" \
  -e "CASTD_PUBLIC_BASE_URL=https://podcast.example.com" \
  -e "CASTD_PODCAST_TITLE=Smoke Test Podcast" \
  -e "CASTD_PODCAST_DESCRIPTION=Container smoke test feed" \
  -e "CASTD_API_TOKEN=${API_TOKEN}" \
  "${IMAGE}" >/dev/null

port_mapping="$(docker port "${CONTAINER_NAME}" 8080 | head -n 1)"
host_port="${port_mapping##*:}"
if [ -z "${host_port}" ]; then
  fail "failed to resolve published port for container ${CONTAINER_NAME}"
fi
BASE_URL="http://127.0.0.1:${host_port}"

# 4. Wait for GET /healthz readiness.
health_body=""
for _ in $(seq 1 30); do
  health_resp="$(curl -sS -w '\n%{http_code}' "${BASE_URL}/healthz" 2>/dev/null || true)"
  health_code="${health_resp##*$'\n'}"
  health_body="${health_resp%$'\n'*}"
  if [ "${health_code}" = "200" ]; then
    break
  fi
  sleep 0.5
done
[ "${health_code:-}" = "200" ] || fail "GET /healthz did not return 200 within timeout (last status: ${health_code:-none})"
assert_contains "${health_body}" '"status":"ok"' "GET /healthz"
echo "Verified GET /healthz"

# 5. Verify unauthenticated requests to /api/episodes are rejected with 401.
unauth_code="$(curl -sS -o /dev/null -w '%{http_code}' "${BASE_URL}/api/episodes")"
[ "${unauth_code}" = "401" ] || fail "unauthenticated GET /api/episodes returned ${unauth_code}, expected 401"
echo "Verified unauthenticated request rejection (401)"

# 6. PUT /api/episodes/smoke-ep and verify response, persisted files, and feed.xml.
put_resp="$(curl -sS -w '\n%{http_code}' \
  -X PUT "${BASE_URL}/api/episodes/smoke-ep" \
  -H "Authorization: Bearer ${API_TOKEN}" \
  -F "audio=@${SAMPLE_MP3};type=audio/mpeg" \
  -F "title=Smoke Episode" \
  -F "description=Smoke test description" \
  -F "published_at=2026-12-16T00:00:00Z")"
put_code="${put_resp##*$'\n'}"
put_body="${put_resp%$'\n'*}"
[ "${put_code}" = "201" ] || fail "PUT /api/episodes/smoke-ep returned ${put_code}, expected 201: ${put_body}"
assert_contains "${put_body}" '"id":"smoke-ep"' "PUT response"
assert_contains "${put_body}" '"duration_seconds":3' "PUT response"
assert_contains "${put_body}" '"enclosure_url":"https://podcast.example.com/episodes/smoke-ep.mp3"' "PUT response"

[ -s "${DATA_DIR}/episodes/smoke-ep.mp3" ] || fail "expected ${DATA_DIR}/episodes/smoke-ep.mp3 to exist and be non-empty"
[ -f "${DATA_DIR}/.castd/state.json" ] || fail "expected ${DATA_DIR}/.castd/state.json to exist"
[ -f "${DATA_DIR}/feed.xml" ] || fail "expected ${DATA_DIR}/feed.xml to exist"

assert_file_contains "${DATA_DIR}/feed.xml" "<title>Smoke Test Podcast</title>"
assert_file_contains "${DATA_DIR}/feed.xml" "<itunes:block>yes</itunes:block>"
assert_file_contains "${DATA_DIR}/feed.xml" "<podcast:locked>yes</podcast:locked>"
assert_file_contains "${DATA_DIR}/feed.xml" '<guid isPermaLink="false">smoke-ep</guid>'
assert_file_contains "${DATA_DIR}/feed.xml" "<title>Smoke Episode</title>"
assert_file_contains "${DATA_DIR}/feed.xml" "<itunes:duration>3</itunes:duration>"
assert_file_contains "${DATA_DIR}/feed.xml" "https://podcast.example.com/episodes/smoke-ep.mp3"
echo "Verified PUT /api/episodes/smoke-ep and feed.xml generation"

# 7. GET /api/episodes/smoke-ep returns 200 with expected episode metadata.
get_resp="$(curl -sS -w '\n%{http_code}' \
  -H "Authorization: Bearer ${API_TOKEN}" \
  "${BASE_URL}/api/episodes/smoke-ep")"
get_code="${get_resp##*$'\n'}"
get_body="${get_resp%$'\n'*}"
[ "${get_code}" = "200" ] || fail "GET /api/episodes/smoke-ep returned ${get_code}, expected 200: ${get_body}"
assert_contains "${get_body}" '"id":"smoke-ep"' "GET response"
assert_contains "${get_body}" '"title":"Smoke Episode"' "GET response"
echo "Verified GET /api/episodes/smoke-ep"

# 8. DELETE /api/episodes/smoke-ep removes the episode, MP3 file, and feed entry.
delete_code="$(curl -sS -o /dev/null -w '%{http_code}' \
  -X DELETE "${BASE_URL}/api/episodes/smoke-ep" \
  -H "Authorization: Bearer ${API_TOKEN}")"
[ "${delete_code}" = "204" ] || fail "DELETE /api/episodes/smoke-ep returned ${delete_code}, expected 204"

after_delete_code="$(curl -sS -o /dev/null -w '%{http_code}' \
  -H "Authorization: Bearer ${API_TOKEN}" \
  "${BASE_URL}/api/episodes/smoke-ep")"
[ "${after_delete_code}" = "404" ] || fail "GET after DELETE returned ${after_delete_code}, expected 404"
[ ! -e "${DATA_DIR}/episodes/smoke-ep.mp3" ] || fail "expected ${DATA_DIR}/episodes/smoke-ep.mp3 to be removed after DELETE"
assert_file_not_contains "${DATA_DIR}/feed.xml" "smoke-ep"
echo "Verified DELETE /api/episodes/smoke-ep and cleanup"

echo "Container smoke test passed for ${IMAGE}"
