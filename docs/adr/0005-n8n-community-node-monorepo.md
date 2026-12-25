# ADR 0005: Maintain `n8n-nodes-castd` in a Monorepo Package with Minimal Dependencies

Status: accepted

## Context and Decision

Automation pipelines using n8n currently need hand-crafted multipart HTTP requests and custom binary validation scripts to interact with the `castd` Phase 1 management API.

We decided to maintain an official n8n community node (`n8n-nodes-castd`) inside this repository under `packages/n8n-nodes-castd/` with the following design choices:

- **Monorepo placement isolated from Go/OCI builds:** Co-locating `packages/n8n-nodes-castd/` with `castd` keeps the node aligned with `internal/api` and OpenAPI 3.1 contract changes. Excluding `packages` in `.dockerignore` ensures the Go daemon image and root `go.mod` ([ADR 0001](./0001-go-stdlib-and-pure-go-mp3.md)) remain completely unaffected.
- **Pragmatic minimal dependency policy:** Prefer Node.js built-ins and `n8n-workflow` (declared in `peerDependencies`) first. Minimal, well-maintained runtime dependencies are permitted when they simplify protocol handling or n8n compatibility, pinned via `package-lock.json` and monitored by Dependabot.
- **CommonJS build targeting Node.js `>=22`:** Emit CommonJS JavaScript and declarations under `dist/` for compatibility with n8n's community node loader.
- **Authenticated credential verification:** Configure the `CastdApi` credential test to call `GET /api/episodes` rather than the unauthenticated `GET /healthz`, verifying both reachability and Bearer token validity.
- **Full Phase 1 API coverage, source/TTS agnostic:** Cover `Episode: Upsert` (`PUT /api/episodes/{id}`), `Episode: List` (`GET /api/episodes`), `Episode: Get` (`GET /api/episodes/{id}`), `Episode: Delete` (`DELETE /api/episodes/{id}`), and `System: Health Check` (`GET /healthz`), without embedding audio-source, LLM, or TTS logic.
- **Decoupled npm release lifecycle:** Trigger npm publishing exclusively from `n8n-nodes-castd/vX.Y.Z` tags using `npm publish --provenance` (OIDC Trusted Publishing), independent from root Go/OCI `vX.Y.Z` tags.

## Considered Options

- **Separate repository for `n8n-nodes-castd`:** Cleanly isolates CI and issue tracking, but splits API contract changes across two repositories and adds cross-repo coordination overhead.
- **Strict zero-runtime-dependency mandate:** Minimizes supply-chain footprint in all cases, but could force brittle hand-rolled workarounds if a small, well-maintained helper is later needed for n8n compatibility.
- **Testing `CastdApi` credentials against `GET /healthz`:** Lightweight check, but passes even with an invalid Bearer token because `/healthz` is intentionally unauthenticated.

## Consequences

- Root `go.mod`, `Dockerfile`, and existing Go/container workflows remain unchanged.
- Node CI runs in a dedicated path-filtered workflow (`.github/workflows/n8n-node.yml`) and tracks updates via a dedicated Dependabot entry (`/packages/n8n-nodes-castd`).
- Contributors working on `packages/n8n-nodes-castd/` need Node.js `>=22` and `npm`.
- Future API contract changes can update `internal/api` and `packages/n8n-nodes-castd/` together in the same pull request or stack.

<details>
<summary>日本語</summary>

# ADR 0005: `n8n-nodes-castd` を最小依存方針のモノレポパッケージとして管理する

ステータス: accepted

## 背景と決定

n8n を利用した自動化パイプラインから `castd` Phase 1 管理 API を呼び出す際、現在は multipart HTTP リクエストの手組みとバイナリ検証スクリプトの個別管理が必要になっている。

そのため、公式の n8n Community Node（`n8n-nodes-castd`）を本リポジトリ内の `packages/n8n-nodes-castd/` に配置し、以下の方針で管理することを決定した。

- **Go / OCI ビルドから分離したモノレポ配置:** `internal/api` や OpenAPI 3.1 契約と同じリポジトリに同居させることで追従性を高める。`.dockerignore` で `packages` を除外し、Go デーモンのコンテナイメージおよびルート `go.mod`（[ADR 0001](./0001-go-stdlib-and-pure-go-mp3.md)）へ影響を与えない。
- **実用的な最小依存方針:** Node.js 標準 API と `peerDependencies` の `n8n-workflow` を第一選択とし、プロトコル処理や n8n 互換性のために必要な場合は最小限かつ保守された実行時依存を許容する。バージョンは `package-lock.json` で固定し、Dependabot で追従する。
- **Node.js `>=22` 向け CommonJS ビルド:** n8n の Community Node ローダーとの互換性のため、`dist/` 配下に CommonJS 形式の JavaScript と型定義を出力する。
- **認証込みの Credential 検証:** `CastdApi` の接続テスト先には認証不要の `GET /healthz` ではなく `GET /api/episodes` を採用し、疎通と Bearer トークンの正当性の両方を検証する。
- **Phase 1 全 API 対応・ソース/TTS 非依存:** `Episode: Upsert`（`PUT /api/episodes/{id}`）、`Episode: List`（`GET /api/episodes`）、`Episode: Get`（`GET /api/episodes/{id}`）、`Episode: Delete`（`DELETE /api/episodes/{id}`）、`System: Health Check`（`GET /healthz`）を提供し、音声生成元・LLM・TTS 固有の処理は含めない。
- **独立した npm リリース系統:** npm 公開はルート Go / OCI の `vX.Y.Z` タグとは切り離し、`n8n-nodes-castd/vX.Y.Z` タグを契機に `npm publish --provenance`（OIDC Trusted Publishing）で実行する。

## 検討した選択肢

- **別リポジトリでの管理:** CI や Issue 管理は完全に分離できるが、API 契約変更のたびに 2 リポジトリ間で同期コストが発生する。
- **厳格なランタイム依存ゼロの強制:** サプライチェーン面は最小になるが、n8n 互換性のために小さな実績ある依存が有用な場合に脆い自作実装を強いられる可能性がある。
- **`GET /healthz` による Credential テスト:** 軽量だが `/healthz` は認証不要のため、誤った Bearer トークンでも成功してしまう。

## 影響・結果

- ルートの `go.mod`、`Dockerfile`、既存の Go / コンテナワークフローは変更不要。
- Node 向け CI はパスフィルタ付きの専用ワークフロー（`.github/workflows/n8n-node.yml`）で実行し、依存更新は Dependabot（`/packages/n8n-nodes-castd`）で追跡する。
- `packages/n8n-nodes-castd/` の開発には Node.js `>=22` と `npm` が必要になる。
- 将来の API 契約変更時に、`internal/api` と `packages/n8n-nodes-castd/` を同一 PR またはスタックで合わせて更新できる。

</details>
