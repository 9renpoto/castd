# Project Goals

How success is measured, overall and per subsystem. Every goal has a metric,
a baseline, a target, a guardrail, and a measurement method. Ordering sets
priority when goals conflict; consult [PRINCIPLES.md](PRINCIPLES.md) when
resolving tradeoffs. Humans approve changes to project-level goals.

## Project goals

### G1 — Publish private podcasts atomically from MP3 upload to static delivery

- **Metric:** Pass rate of Go race-enabled tests (`go test -race ./...`) and container E2E smoke tests (Hurl + read-only Nginx verifying private `feed.xml` tags, `<itunes:duration>`, Byte-Range streaming, `.castd/` blocking, and idempotent upsert/delete).
- **Baseline:** Measured 2027-01-01 locally: `go list -m all` reported 1 module (0 third-party runtime dependencies); `gofmt -s -l .` and `go vet ./...` passed; `go test -race -cover ./...` passed 7/7 packages (`cmd/castd` 68.8%, `cmd/openapi` 49.4%, `internal/api` 71.8%, `internal/config` 95.2%, `internal/mp3` 84.6%, `internal/rss` 92.3%, `internal/storage` 77.8%). Docker Compose Hurl smoke test was not run locally in this session (verified in CI).
- **Target:** 100% passing on every commit and release (standard).
- **Guardrail:** 0 third-party runtime dependencies in `go.mod` (`go list -m all` prints only 1 module, P3); container starts cleanly under hardened flags (`--read-only --user 65532:65532 --cap-drop=ALL --security-opt no-new-privileges`, P1, P4).
- **Method:** `gofmt -s -l . && go vet ./... && go test -race ./...` and `docker compose --profile smoke up --build --abort-on-container-exit --exit-code-from smoke`.

### G2 — Keep the OpenAPI 3.1 contract and `n8n-nodes-castd` aligned with the management API

- **Metric:** Redocly lint error count on generated `public/openapi.yaml`, plus pass rate of `n8n-nodes-castd` typecheck, unit tests, live `castd` integration tests, and `pack:check` (alongside `.github/scripts` tests).
- **Baseline:** Measured 2027-01-01 locally: `.github/scripts/*.test.ts` passed 17/17 (100.00% line coverage); `packages/n8n-nodes-castd` passed `typecheck`, `test:coverage` 30/30 (95.88% line coverage, 86.27% branch), `test:integration` 10/10 against the built `castd` binary, and `pack:check` (20 files, 20.4 kB packed / 78.3 kB unpacked). OpenAPI generation and Redocly lint were not run locally in this session (verified in CI).
- **Target:** 0 Redocly errors and 100% passing across unit, live integration, and `pack:check` checks (standard).
- **Guardrail:** Go (`coverage/go.out`) and `packages/n8n-nodes-castd` coverage do not regress below baseline; `packages/` remains excluded from the OCI build context (P6).
- **Method:** `go generate ./internal/api && npx --yes @redocly/cli@2.95.0 lint public/openapi.yaml`, and in `packages/n8n-nodes-castd`: `npm run typecheck && npm run test:coverage && npm run test:integration && npm run pack:check`.

### G3 — Distribute a minimal, hardened multi-architecture OCI image reproducibly

- **Metric:** Pass rate of `linux/amd64` and `linux/arm64` distroless builds, hardened `--version` execution, and the `examples/nginx` token-file permission smoke test (`640` / GID `65532`).
- **Baseline:** Not run locally in this session; verified by the `container` job in [`.github/workflows/ci.yml`](.github/workflows/ci.yml) and release publishing in [`.github/workflows/release-image.yml`](.github/workflows/release-image.yml).
- **Target:** 100% passing CI `container` job and SBOM + build provenance attestation attached on every release tag (standard).
- **Guardrail:** Maintain `CGO_ENABLED=0` static distroless binary with no writable path required outside `CASTD_DATA_DIR` (P1, P3).
- **Method:** `container` job in [`.github/workflows/ci.yml`](.github/workflows/ci.yml) and [`.github/workflows/release-image.yml`](.github/workflows/release-image.yml).

## Subsystem goals

### `internal/mp3`, `internal/rss`, and `internal/storage` → serves G1

- **Metric:** `go test -race -cover` pass rate and statement coverage for each package.
- **Baseline:** Measured 2027-01-01: 3/3 packages passed (`internal/mp3` 84.6%, `internal/rss` 92.3%, `internal/storage` 77.8%).
- **Target:** 100% passing with statement coverage maintained at or above baseline (standard).
- **Guardrail:** 0 `ffprobe` or C/CGO dependencies; 0 writes outside `.castd/tmp/` staging before atomic rename (P1, P3).
- **Method:** `go test -race -cover ./internal/mp3 ./internal/rss ./internal/storage`.

### `internal/api` and `cmd/openapi` → serves G2

- **Metric:** `go test -race -cover` pass rate and Redocly lint error count on generated `public/openapi.yaml`.
- **Baseline:** Measured 2027-01-01: 2/2 packages passed (`internal/api` 71.8%, `cmd/openapi` 49.4%). Redocly lint not run locally (verified in CI).
- **Target:** 100% passing tests and 0 Redocly errors (standard).
- **Guardrail:** 0 third-party runtime dependencies in `go.mod`; 0 committed `public/openapi.yaml` files (P3, P6).
- **Method:** `go test -race -cover ./internal/api ./cmd/openapi` and `go generate ./internal/api && npx --yes @redocly/cli@2.95.0 lint public/openapi.yaml`.

### `packages/n8n-nodes-castd` → serves G2

- **Metric:** Pass rate of typecheck, unit tests with coverage, live `castd` integration tests, and `pack:check`.
- **Baseline:** Measured 2027-01-01: `typecheck` passed, `test:coverage` 30/30 (95.88% line), `test:integration` 10/10, `pack:check` passed (20 files, 20.4 kB packed).
- **Target:** 100% passing across all checks (standard).
- **Guardrail:** 0 audio-source/TTS/LLM-specific logic bundled; `CastdApi` credential test calls authenticated `GET /api/episodes` (P2, P6).
- **Method:** In `packages/n8n-nodes-castd`, run `npm run typecheck && npm run test:coverage && npm run test:integration && npm run pack:check`.

### `Dockerfile` and `examples/nginx` → serves G3

- **Metric:** Pass rate of the `container` job (multi-arch build, hardened `--version`, and `examples/nginx` token-permission smoke).
- **Baseline:** Not run locally in this session (verified in CI).
- **Target:** 100% passing CI `container` job (standard).
- **Guardrail:** Keep `readOnlyRootFilesystem: true`, UID/GID `65532:65532`, and `.castd/` dotfile blocking in the reference config (P1, P4).
- **Method:** `container` job in [`.github/workflows/ci.yml`](.github/workflows/ci.yml).

## Met goals

<!-- Move achieved goals here with the date and final number. Don't delete
     them; they are the evidence the system works. -->

<details>
<summary>日本語</summary>

# プロジェクト目標

全体およびサブシステムごとの成功指標。すべての目標は指標（Metric）・基準値（Baseline）・目標値（Target）・ガードレール（Guardrail）・測定方法（Method）の 5 要素を持つ。目標が競合する場合は上から順に優先し、判断には [設計原則](PRINCIPLES.md) を参照する。プロジェクト目標の変更には運用者の明示的な承認を得る。

## Project goals

### G1 — MP3 アップロードから静的配信まで原子的に破綻なく公開できる

- **Metric:** Go のレース検知付きテストスイート（`go test -race ./...`）およびコンテナ E2E スモーク（Hurl + 読み取り専用 Nginx での `feed.xml` 非公開タグ・`<itunes:duration>`・Byte-Range 配信・`.castd/` 遮断・冪等更新／削除）の合格率。
- **Baseline:** 2027-01-01 ローカル実測: `go list -m all` は 1 モジュール（外部実行時依存 0 件）、`gofmt -s -l .` と `go vet ./...` は合格、`go test -race -cover ./...` は 7/7 パッケージ合格（`cmd/castd` 68.8%、`cmd/openapi` 49.4%、`internal/api` 71.8%、`internal/config` 95.2%、`internal/mp3` 84.6%、`internal/rss` 92.3%、`internal/storage` 77.8%）。Docker Compose Hurl スモークテストはこのセッションではローカル未実行（CI で確認）。
- **Target:** 全コミット・リリースで 100% 合格（標準）。
- **Guardrail:** `go.mod` のサードパーティ実行時依存 0 件（`go list -m all` が 1 モジュールのみ、P3）。堅牢化フラグ（`--read-only --user 65532:65532 --cap-drop=ALL --security-opt no-new-privileges`）下での起動成功（P1、P4）。
- **Method:** `gofmt -s -l . && go vet ./... && go test -race ./...` および `docker compose --profile smoke up --build --abort-on-container-exit --exit-code-from smoke`。

### G2 — OpenAPI 3.1 契約と `n8n-nodes-castd` が管理 API と乖離しない

- **Metric:** 生成した `public/openapi.yaml` の Redocly lint エラー件数、および `n8n-nodes-castd` の型検査・単体テスト・ライブ `castd` 結合テスト・`pack:check` 合格率（あわせて `.github/scripts` テスト）。
- **Baseline:** 2027-01-01 ローカル実測: `.github/scripts/*.test.ts` は 17/17 件合格（行カバレッジ 100.00%）。`packages/n8n-nodes-castd` は `typecheck` 合格、`test:coverage` 30/30 件合格（行カバレッジ 95.88%、ブランチ 86.27%）、ビルド済み `castd` バイナリに対する `test:integration` 10/10 件合格、`pack:check` 合格（20 ファイル、20.4 kB packed / 78.3 kB unpacked）。OpenAPI 生成と Redocly lint はこのセッションではローカル未実行（CI で確認）。
- **Target:** Redocly エラー 0 件、単体・ライブ結合・`pack:check` すべて 100% 合格（標準）。
- **Guardrail:** Go（`coverage/go.out`）および `packages/n8n-nodes-castd` のカバレッジがベースラインを下回らないこと、`packages/` が OCI ビルドコンテキストに含まれないこと（P6）。
- **Method:** `go generate ./internal/api && npx --yes @redocly/cli@2.95.0 lint public/openapi.yaml`、および `packages/n8n-nodes-castd` での `npm run typecheck && npm run test:coverage && npm run test:integration && npm run pack:check`。

### G3 — 最小・堅牢なマルチアーキ OCI イメージを再現可能に配布できる

- **Metric:** `linux/amd64`・`linux/arm64` distroless イメージのビルド、`--version` 堅牢実行、`examples/nginx` のトークンファイル権限スモーク（`640` / GID `65532`）の合格率。
- **Baseline:** このセッションではローカル未実行。[`.github/workflows/ci.yml`](.github/workflows/ci.yml) の `container` ジョブおよび [`.github/workflows/release-image.yml`](.github/workflows/release-image.yml) で検証。
- **Target:** CI `container` ジョブ 100% 合格、タグ時の SBOM および build provenance attestation 付与成功（標準）。
- **Guardrail:** `CGO_ENABLED=0` の distroless 静的バイナリ維持、`CASTD_DATA_DIR` 以外に書き込みパスを要求しないこと（P1、P3）。
- **Method:** [`.github/workflows/ci.yml`](.github/workflows/ci.yml) の `container` ジョブおよび [`.github/workflows/release-image.yml`](.github/workflows/release-image.yml)。

## Subsystem goals

### `internal/mp3`・`internal/rss`・`internal/storage` → serves G1

- **Metric:** 対象パッケージの `go test -race -cover` 合格率とステートメントカバレッジ。
- **Baseline:** 2027-01-01 実測: 3/3 パッケージ合格（`internal/mp3` 84.6%、`internal/rss` 92.3%、`internal/storage` 77.8%）。
- **Target:** テスト 100% 合格、ステートメントカバレッジをベースライン以上に維持（標準）。
- **Guardrail:** `ffprobe` や C/CGO への依存ゼロ、原子的リネーム前の書き込みを `.castd/tmp/` 外に出さないこと（P1、P3）。
- **Method:** `go test -race -cover ./internal/mp3 ./internal/rss ./internal/storage`。

### `internal/api`・`cmd/openapi` → serves G2

- **Metric:** API テスト合格率と `public/openapi.yaml` の Redocly lint エラー件数。
- **Baseline:** 2027-01-01 実測: 2/2 パッケージ合格（`internal/api` 71.8%、`cmd/openapi` 49.4%）。Redocly lint はローカル未実行（CI で確認）。
- **Target:** テスト 100% 合格、Redocly エラー 0 件（標準）。
- **Guardrail:** `go.mod` の実行時依存ゼロ、`public/openapi.yaml` の Git コミット 0 件（P3、P6）。
- **Method:** `go test -race -cover ./internal/api ./cmd/openapi` および `go generate ./internal/api && npx --yes @redocly/cli@2.95.0 lint public/openapi.yaml`。

### `packages/n8n-nodes-castd` → serves G2

- **Metric:** 型検査・単体テスト（カバレッジ付き）・ライブ `castd` 結合テスト・`pack:check` の合格率。
- **Baseline:** 2027-01-01 実測: `typecheck` 合格、`test:coverage` 30/30 件合格（行カバレッジ 95.88%）、`test:integration` 10/10 件合格、`pack:check` 合格（20 ファイル、20.4 kB packed）。
- **Target:** 全チェック 100% 合格（標準）。
- **Guardrail:** 音声生成元・TTS・LLM 固有ロジックの混入 0 件、`CastdApi` Credential テストが認証付き `GET /api/episodes` を呼ぶこと（P2、P6）。
- **Method:** `packages/n8n-nodes-castd` での `npm run typecheck && npm run test:coverage && npm run test:integration && npm run pack:check`。

### `Dockerfile`・`examples/nginx` → serves G3

- **Metric:** `container` ジョブ（マルチアーキビルド・`--version` 堅牢実行・`examples/nginx` トークン権限スモーク）の合格率。
- **Baseline:** このセッションではローカル未実行（CI で確認）。
- **Target:** CI `container` ジョブ 100% 合格（標準）。
- **Guardrail:** `readOnlyRootFilesystem: true`・UID/GID `65532:65532`・`.castd/` 遮断設定を維持（P1、P4）。
- **Method:** [`.github/workflows/ci.yml`](.github/workflows/ci.yml) の `container` ジョブ。

## Met goals

<!-- 達成した目標は削除せず、日付と最終値を添えてここへ移動する -->

</details>
