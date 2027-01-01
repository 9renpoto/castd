# Design Principles

Durable decision rules for resolving design tradeoffs in this project. When two
principles conflict, the earlier one wins. Agents: load this file before
proposing options on any tradeoff. Humans approve changes to this file.

## P1 — Publish atomically on the shared data directory over raw write speed

**Rule:** Even when simpler direct writes or higher raw throughput are available, stage every update to `episodes/{id}.mp3`, `feed.xml`, and `.castd/state.json` under `.castd/tmp/` on the same filesystem, `fsync`, and replace via atomic `rename(2)`, serialized by an in-process `sync.Mutex` and Unix `flock` on `.castd/lock`.

**Because:** A separate read-only static web server serves the same data directory concurrently, so clients must never observe a partially written MP3 or a `feed.xml` referencing missing audio.

**Example:** Reject direct writes into `episodes/{id}.mp3` and staging under `/tmp` outside `CASTD_DATA_DIR`; route all writes through `.castd/tmp/` atomic renames ([ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)).

## P2 — Stay a headless, audio-source-agnostic management API over bundling delivery or generation

**Rule:** Favor a narrow daemon boundary over single-container convenience: `castd` handles only authenticated MP3 ingestion and atomic RSS generation (`GET /healthz`, `/api/episodes*`). Delegate TLS termination, subscriber HTTP Basic authentication, Byte-Range streaming, dotfile blocking, management web UI, and audio generation (TTS/LLM) to external components.

**Because:** Static delivery and edge authentication belong to mature reverse proxies such as Nginx or Caddy, keeping the daemon's attack surface and maintenance small while remaining reusable across any audio pipeline.

**Example:** Do not embed static serving or Basic auth in `castd`; keep the read-only Nginx reference setup in `examples/nginx/`, and keep TTS/LLM logic out of `n8n-nodes-castd` ([ADR 0003](docs/adr/0003-management-api-and-static-server-separation.md), [ADR 0005](docs/adr/0005-n8n-community-node-monorepo.md)).

## P3 — Zero third-party Go runtime dependencies and pure-Go static builds over framework convenience

**Rule:** Favor zero external runtime dependencies in `go.mod`, `CGO_ENABLED=0`, and the Go standard library over web frameworks or external binaries. Implement MP3 validation and duration parsing in pure Go, and confine OpenAPI 3.1 generation to build-time tooling.

**Because:** A single static binary running on `distroless:nonroot` minimizes container size, CVE churn, and supply-chain exposure while preserving `readOnlyRootFilesystem: true`.

**Example:** Reject Huma v2, SQLite/CGO, and bundling `ffprobe`; use pure-Go parsing in `internal/mp3` and build-time `swag` v2 generation via `go generate ./internal/api` ([ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md), [ADR 0004](docs/adr/0004-swag-generated-openapi.md)).

## P4 — Fail closed on auth, input validation, and internal metadata isolation over permissive defaults

**Rule:** Prefer safe defaults over easy first startup: require a Bearer token on the management API (unauthenticated startup requires explicit `CASTD_ALLOW_UNAUTHENTICATED=true`), strictly validate episode IDs, URLs, and MP3 frames, and isolate internal state and staging files under `.castd/` away from public media files.

**Because:** Permissive defaults and loose validation risk exposing private audio, path traversal, or broken enclosures on podcast clients.

**Example:** Refuse to start without a configured token, measure MP3 duration instead of trusting client claims, and group internal files under `.castd/` so a single dotfile deny rule blocks them ([ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md), [ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md), [README](README.md)).

## P5 — Prefer explicit idempotent API semantics and schema-versioned state over implicit convenience

**Rule:** Prefer caller-supplied IDs with idempotent `PUT /api/episodes/{id}` and a single schema-versioned JSON state index (`channels.default.episodes`) over implicit server-assigned creation.

**Because:** Retrying automation pipelines must never create duplicate episodes, and the versioned layout leaves room for future multi-channel and retention features without breaking existing data.

**Example:** Treat `PUT /api/episodes/{id}` idempotently (`201` created / `200` updated) and persist `schema_version: 1` with `created_at`/`updated_at` timestamps ([ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)).

## P6 — Keep daemon, OpenAPI, and n8n contracts aligned in a monorepo without coupling runtimes or releases

**Rule:** Co-locate `internal/api`, OpenAPI 3.1 annotations, and `packages/n8n-nodes-castd` for single-PR contract verification, while excluding `packages/` from OCI builds via `.dockerignore`, keeping `public/openapi.yaml` untracked as a build artifact, and releasing npm independently under `n8n-nodes-castd/vX.Y.Z`. In `n8n-nodes-castd`, prefer Node.js built-ins and `n8n-workflow` first with minimal runtime dependencies.

**Because:** API contract changes can be tested end-to-end against a real `castd` binary in one pull request without polluting the Go container image or coupling npm release cadence.

**Example:** Have the `CastdApi` credential test call authenticated `GET /api/episodes` instead of `/healthz` and run live integration tests in CI while excluding `packages/` in `.dockerignore` ([ADR 0004](docs/adr/0004-swag-generated-openapi.md), [ADR 0005](docs/adr/0005-n8n-community-node-monorepo.md)).

## Changelog

- 2027-01-01 — Initial set (P1–P6), derived from ADRs 0001–0005 and approved by the maintainer.

<details>
<summary>日本語</summary>

# 設計原則

このプロジェクトで設計上のトレードオフを判断するための恒久的なルール。原則が競合する場合は上から順に優先する。変更には運用者の明示的な承認を得る。

## P1 — 共有データディレクトリ上の原子的公開を書き込み速度より優先する

**Rule:** 単純な直接書き込みや生のスループットと競合しても、`episodes/{id}.mp3`・`feed.xml`・`.castd/state.json` のすべての更新は同一ファイルシステム上の `.castd/tmp/` に一時作成・`fsync` したうえで `rename(2)` により原子置換し、プロセス内 `sync.Mutex` と `.castd/lock` の Unix `flock` で直列化する。

**Because:** 別の読み取り専用静的 Web サーバーが同一データディレクトリを並行配信するため、クライアントが書きかけの MP3 や実体未配置の `feed.xml` を読む事態を完全に防ぐ必要がある。

**Example:** `episodes/{id}.mp3` への直接書き込みや `CASTD_DATA_DIR` 外の `/tmp` へのステージングを採用せず、すべて `.castd/tmp/` 経由の原子的リネームで更新する（[ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)）。

## P2 — 音声生成や購読者向け静的配信を抱え込まず、ヘッドレス管理 API に徹する

**Rule:** 単一コンテナ完結の利便性より狭い責務を優先し、`castd` は認証付き MP3 取り込みと原子的 RSS 生成（`GET /healthz`・`/api/episodes*`）のみを担う。TLS 終端、購読者向け HTTP Basic 認証、Byte-Range 配信、ドットファイル遮断、管理 Web UI、音声生成（TTS・LLM）は外部に委譲する。

**Because:** 静的配信やエッジ認証は Nginx や Caddy などの成熟したリバースプロキシの責務であり、デーモンの攻撃面と保守範囲を最小限に保ちつつ、あらゆる音声パイプラインから再利用できるようにするため。

**Example:** 購読クライアント向け配信や Basic 認証は組み込まず、読み取り専用 Nginx の構成例を `examples/nginx/` に分離する。`n8n-nodes-castd` にも TTS や LLM 固有の処理を入れない（[ADR 0003](docs/adr/0003-management-api-and-static-server-separation.md)・[ADR 0005](docs/adr/0005-n8n-community-node-monorepo.md)）。

## P3 — Go の外部ランタイム依存ゼロと純粋 Go 静的ビルドをフレームワークの利便性より優先する

**Rule:** Web フレームワークや外部バイナリの利便性より、`go.mod` の外部実行時依存ゼロ・`CGO_ENABLED=0`・標準ライブラリ中心設計を優先する。MP3 検証・再生時間計測は純粋 Go で実装し、OpenAPI 3.1 生成もビルド時専用ツールに留める。

**Because:** `distroless:nonroot` 上で動く単一静的バイナリを維持することで、コンテナサイズ・CVE 追従コスト・サプライチェーン露出を最小化し、`readOnlyRootFilesystem: true` を破綻させないため。

**Example:** Huma v2・SQLite/CGO・`ffprobe` 同梱を採らず、`internal/mp3` の純粋 Go 解析と `go generate ./internal/api` 経由のビルド時 `swag` v2 生成を採用する（[ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md)・[ADR 0004](docs/adr/0004-swag-generated-openapi.md)）。

## P4 — 認証・入力検証・内部状態分離は安全側（fail-closed）を初期設定の容易さより優先する

**Rule:** 起動しやすさより安全な既定値を優先し、管理 API は Bearer トークン必須（無認証起動は `CASTD_ALLOW_UNAUTHENTICATED=true` の明示オプトインのみ）、エピソード ID・URL・MP3 フレームは厳格検証とし、内部状態と一時領域は `.castd/` 配下へ集約して公開ファイルと分離する。

**Because:** 設定ミスによる非公開音声の露出、パストラバーサル、不正なエンクロージャによるポッドキャストクライアントの再生失敗を防ぐため。

**Example:** トークン未設定時は起動を拒否し、クライアント申告の再生時間を信用せず MP3 フレームを自前検証する。内部状態は `.castd/` にまとめ、静的サーバーの単一ドットファイル拒否ルールで遮断できるようにする（[ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md)・[ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)・[README](README.md)）。

## P5 — 冪等な API 契約とスキーマバージョン付き永続状態を暗黙の利便性より優先する

**Rule:** サーバー採番による暗黙の作成より、呼び出し元が ID を指定する冪等な `PUT /api/episodes/{id}` と、`schema_version` および `channels.default.episodes` を持つ単一 JSON 状態インデックスを優先する。

**Because:** 自動化パイプラインからの再実行でもエピソード重複を防ぎ、将来のマルチチャンネル化や保持期間ローテーションを破壊的変更なしで追加できる余地を残すため。

**Example:** `PUT /api/episodes/{id}` で作成（`201`）と置換（`200`）を冪等に扱い、状態ファイルに `schema_version: 1` と `created_at`/`updated_at` を保持する（[ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)）。

## P6 — モノレポで契約追従を保ちつつ、Go/OCI ランタイムと npm 配布系統は疎結合に保つ

**Rule:** `internal/api` と OpenAPI 3.1・`packages/n8n-nodes-castd` は同一リポジトリで追従・結合検証しつつ、`.dockerignore` で `packages/` を OCI ビルドから除外し、`public/openapi.yaml` は Git 追跡しないビルド成果物とし、npm 公開は独立タグ（`n8n-nodes-castd/vX.Y.Z`）で管理する。`n8n-nodes-castd` は Node.js 標準 API と `n8n-workflow` を第一選択とする最小依存方針をとる。

**Because:** API 契約変更を 1 つの PR でライブ結合テストまで完結させながら、Go デーモンのイメージ純度と npm パッケージの独立リリース速度を両立できるため。

**Example:** `n8n-nodes-castd` の Credential テストは未認証 `/healthz` ではなく認証付き `GET /api/episodes` を呼び、CI では実バイナリの `castd` に対する結合テストを実行する一方、`Dockerfile` には `packages/` を含めない（[ADR 0004](docs/adr/0004-swag-generated-openapi.md)・[ADR 0005](docs/adr/0005-n8n-community-node-monorepo.md)）。

## 変更履歴

- 2027-01-01 — 既存の ADR（0001〜0005）と運用方針をもとに、運用者の承認を得て P1〜P6 の初版を作成。

</details>
