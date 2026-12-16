# 1. Wait for castd readiness via /healthz.
GET http://castd:8080/healthz
[Options]
retry: 30
retry-interval: 500ms
HTTP 200
[Asserts]
header "Content-Type" contains "application/json"
jsonpath "$.status" == "ok"

# 2. Verify unauthenticated requests to /api/episodes are rejected with 401.
GET http://castd:8080/api/episodes
HTTP 401
[Asserts]
header "WWW-Authenticate" == "Bearer"
jsonpath "$.error.code" == "unauthorized"

# 3. Upload an episode with valid MP3 audio and metadata.
PUT http://castd:8080/api/episodes/smoke-ep
Authorization: Bearer {{api_token}}
[MultipartFormData]
audio: file,sample.mp3; audio/mpeg
title: Smoke Episode
description: Smoke test description
published_at: 2026-12-16T00:00:00Z
HTTP 201
[Asserts]
jsonpath "$.id" == "smoke-ep"
jsonpath "$.title" == "Smoke Episode"
jsonpath "$.duration_seconds" == 1
jsonpath "$.size_bytes" == 4056
jsonpath "$.enclosure_url" == "https://podcast.example.com/episodes/smoke-ep.mp3"

# 4. Verify generated feed.xml served via the read-only static server.
GET http://static:8080/feed.xml
[Options]
retry: 10
retry-interval: 200ms
HTTP 200
[Asserts]
xpath "string(//channel/title)" == "Smoke Test Podcast"
xpath "string(//channel/*[local-name()='block'])" == "yes"
xpath "string(//channel/*[local-name()='locked'])" == "yes"
xpath "count(//channel/item)" == 1
xpath "string(//channel/item[1]/guid)" == "smoke-ep"
xpath "string(//channel/item[1]/guid/@isPermaLink)" == "false"
xpath "string(//channel/item[1]/title)" == "Smoke Episode"
xpath "string(//channel/item[1]/*[local-name()='duration'])" == "1"
xpath "string(//channel/item[1]/enclosure/@url)" == "https://podcast.example.com/episodes/smoke-ep.mp3"
xpath "string(//channel/item[1]/enclosure/@length)" == "4056"

# 5. Verify MP3 enclosure delivery with Byte-Range support and dotfile blocking.
GET http://static:8080/episodes/smoke-ep.mp3
HTTP 200
[Asserts]
header "Accept-Ranges" == "bytes"
header "Content-Length" == "4056"

GET http://static:8080/.castd/state.json
HTTP 403

# 6. Verify episode retrieval via the management API.
GET http://castd:8080/api/episodes/smoke-ep
Authorization: Bearer {{api_token}}
HTTP 200
[Asserts]
jsonpath "$.id" == "smoke-ep"
jsonpath "$.title" == "Smoke Episode"
jsonpath "$.duration_seconds" == 1

# 7. Delete the episode and verify API, static enclosure, and feed cleanup.
DELETE http://castd:8080/api/episodes/smoke-ep
Authorization: Bearer {{api_token}}
HTTP 204

GET http://castd:8080/api/episodes/smoke-ep
Authorization: Bearer {{api_token}}
HTTP 404

GET http://static:8080/episodes/smoke-ep.mp3
HTTP 404

GET http://static:8080/feed.xml
HTTP 200
[Asserts]
xpath "count(//channel/item)" == 0
