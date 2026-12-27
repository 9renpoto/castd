# n8n-nodes-castd

[![n8n Node](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml)
[![n8n-nodes-castd Coverage](https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg)](https://github.com/9renpoto/castd/tree/main/packages/n8n-nodes-castd)

> Official n8n community node for the `castd` private podcast management API.

`n8n-nodes-castd` lets [n8n](https://n8n.io/) workflows manage private podcast episodes through the [`castd`](../../README.md) Phase 1 management API without hand-crafted multipart HTTP requests or duplicated binary validation scripts. For the full server API contract, see the [castd OpenAPI 3.1 documentation](https://9renpoto.github.io/castd/) and the root [README](../../README.md).

## Table of Contents

- [Background](#background)
- [Install](#install)
- [Usage](#usage)
  - [Credentials](#credentials)
  - [Operations](#operations)
- [Security](#security)
- [Contributing](#contributing)
- [License](#license)

## Background

Automation workflows calling `castd` previously needed custom multipart HTTP requests and per-workflow binary validation scripts. This package encapsulates the Phase 1 management API contract in a reusable n8n community node.

- **Monorepo placement.** Maintained alongside `castd` so API contract updates stay aligned while keeping the root `go.mod` and container image dependency-free ([ADR 0005](../../docs/adr/0005-n8n-community-node-monorepo.md)).
- **Audio-source agnostic.** Contains no audio-source, LLM, or text-to-speech provider logic.
- **Minimal dependencies.** Relies on Node.js built-ins and the `n8n-workflow` peer dependency.

## Install

### Requirements

- Node.js `>=26.0.0`
- An n8n instance that supports community nodes (`n8nNodesApiVersion: 1`)
- A running `castd` daemon reachable from n8n

### Declarative environment-managed installation

Set the following environment variables on your self-hosted n8n container or process:

```sh
N8N_COMMUNITY_PACKAGES_MANAGED_BY_ENV=true
N8N_COMMUNITY_PACKAGES=n8n-nodes-castd
```

To pin a specific release:

```sh
N8N_COMMUNITY_PACKAGES_MANAGED_BY_ENV=true
N8N_COMMUNITY_PACKAGES=n8n-nodes-castd@0.1.0
```

### n8n UI

1. Open **Settings → Community Nodes**.
2. Select **Install**.
3. Enter `n8n-nodes-castd` and confirm installation.

### Manual npm installation

```sh
npm install n8n-nodes-castd
```

## Usage

### Credentials

Create a **castd API** (`castdApi`) credential with the following fields:

| Field | Required | Example | Description |
| --- | --- | --- | --- |
| **Base URL** (`baseUrl`) | yes | `http://castd:8080` | Base URL of the `castd` management API without query strings or fragments. Trailing slashes are trimmed automatically. |
| **API Token** (`apiToken`) | yes | `replace-with-token` | Bearer token configured on `castd` via `CASTD_API_TOKEN` or `CASTD_API_TOKEN_FILE`. |

When you save or test the credential, n8n sends `GET /api/episodes` with `Authorization: Bearer <token>` rather than calling the unauthenticated `GET /healthz`. This verifies both network reachability and Bearer token validity.

### Operations

| Resource | Operation | HTTP request | Auth | Description |
| --- | --- | --- | --- | --- |
| `Episode` | `Upsert` | `PUT /api/episodes/{id}` | Bearer | Create (`201`) or idempotently replace (`200`) an episode using `multipart/form-data`. |
| `Episode` | `List` | `GET /api/episodes` | Bearer | List all episodes (`200`), emitting one n8n item per episode. |
| `Episode` | `Get` | `GET /api/episodes/{id}` | Bearer | Fetch metadata for a single episode (`200` / `404`). |
| `Episode` | `Delete` | `DELETE /api/episodes/{id}` | Bearer | Delete an episode (`204` / `404`) and emit `{ deleted: true, id }`. |
| `System` | `Health Check` | `GET /healthz` | None | Check daemon storage health (`200` `{"status":"ok"}` / `503`). |

#### `Episode: Upsert` parameters

| Parameter | Required | Default | Description |
| --- | --- | --- | --- |
| **Episode ID** (`episodeId`) | yes | | Identifier matching `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` without `..` (e.g. `ep-2026-12-15`). |
| **Input Binary Field** (`binaryPropertyName`) | yes | `data` | Name of the incoming binary property containing the MP3 file. |
| **Title** (`title`) | yes | | Episode title (1 to 500 characters). |
| **Additional Fields → Description** (`description`) | no | `""` | Episode description (up to 16,384 characters). |
| **Additional Fields → Published At** (`publishedAt`) | no | `""` | Optional RFC 3339 publication timestamp (e.g. `2026-12-15T05:00:00Z`). |
| **Additional Fields → Link** (`link`) | no | `""` | Optional `http(s)` URL (up to 2,048 characters, e.g. `https://example.com/notes/1`). |
| **Additional Fields → Explicit** (`explicit`) | no | `false` | Optional explicit flag. |

#### Pre-flight validation

Before sending any HTTP request for `Episode: Upsert`, the node validates inputs locally:

- The episode ID matches `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` and does not contain `..`.
- The configured binary property exists and contains a non-empty buffer.
- The binary MIME type is not `application/json`, not `text/*`, and does not contain CR/LF control characters.
- `title` is non-empty (up to 500 characters), and optional `description`, `publishedAt`, and `link` stay within API limits.

Invalid MP3 bytes sent with an audio MIME type are still validated in pure Go by `castd` and rejected with HTTP `422` (`invalid_mp3`).

#### Error handling

- API errors returned in the `castd` JSON envelope (`{"error":{"code":"...","message":"..."}}`) are converted into `NodeApiError` with the HTTP status code and error code preserved.
- Pre-flight validation errors throw `NodeOperationError` without sending an HTTP request.
- When **Continue On Fail** is enabled, failed items emit `{ error, statusCode?, code? }` and processing continues with remaining items.

#### Example response

Response body returned by `Episode: Upsert` and `Episode: Get`:

```json
{
  "id": "ep-2026-12-15",
  "title": "Daily Briefing",
  "description": "Summary of today's notes.",
  "published_at": "2026-12-15T05:00:00Z",
  "duration_seconds": 1,
  "size_bytes": 4056,
  "enclosure_url": "https://podcast.example.com/episodes/ep-2026-12-15.mp3",
  "link": "https://example.com/notes/1",
  "explicit": true,
  "created_at": "2026-12-15T05:00:00Z",
  "updated_at": "2026-12-15T05:00:00Z"
}
```

## Security

- **Authenticated credential checks.** `CastdApi` tests against `GET /api/episodes` instead of unauthenticated `GET /healthz`, so invalid Bearer tokens fail immediately during credential setup.
- **Header-injection and input guards.** Multipart filenames and MIME types reject CR/LF control characters, and episode IDs reject path-traversal sequences (`..`).
- **Reproducible installs.** Pin an explicit package version in `N8N_COMMUNITY_PACKAGES` (for example `n8n-nodes-castd@0.1.0`) for self-hosted production deployments.

## Contributing

Issues and pull requests are welcome.

- Write documentation and GitHub text in English with a matching Japanese translation in a closed `<details>` block, as described in [AGENTS.md](../../AGENTS.md).
- Develop test-first. From `packages/n8n-nodes-castd/`, run:

  ```sh
  npm ci
  npm run typecheck
  npm run build
  npm test
  npm run test:coverage
  npm run test:integration
  npm run pack:check
  ```

- `npm run test:integration` builds the `castd` binary automatically (requires Go) and exercises the compiled CommonJS outputs in `dist/` against a live local `castd` instance using `test/smoke/sample.mp3`. To reuse a prebuilt binary instead:

  ```sh
  CASTD_BIN=/path/to/castd npm run test:integration
  ```

### Releasing

Publishing `n8n-nodes-castd` to npm is decoupled from the root Go/OCI container release (`vX.Y.Z` tags). Pushing a `vX.Y.Z` tag never triggers npm publishing, and pushing an `n8n-nodes-castd/vX.Y.Z` tag never triggers the Go/OCI image release.

The [`.github/workflows/release-n8n-node.yml`](../../.github/workflows/release-n8n-node.yml) workflow runs exclusively on tags matching `n8n-nodes-castd/v[0-9]+.[0-9]+.[0-9]+`:

1. Verifies that the tag version matches `version` in `packages/n8n-nodes-castd/package.json` (any mismatch fails before publishing).
2. Runs `npm ci`, `npm run typecheck`, `npm run build`, `npm test`, `npm run pack:check` (with strict tarball file verification), and live `castd` integration tests (`npm run test:integration`).
3. Publishes the package using `npm publish --provenance --access public` via OIDC Trusted Publishing (`id-token: write`, no `NODE_AUTH_TOKEN` secret).

To cut a release after bumping `version` in `packages/n8n-nodes-castd/package.json` and merging to `main`:

```sh
git tag n8n-nodes-castd/v0.1.0
git push origin n8n-nodes-castd/v0.1.0
```

#### One-time npm Trusted Publishing setup

On [npmjs.com](https://www.npmjs.com/), open the `n8n-nodes-castd` package **Settings → Trusted Publisher → GitHub Actions** and configure:

| Field | Value |
| --- | --- |
| Repository owner | `9renpoto` |
| Repository name | `castd` |
| Workflow filename | `release-n8n-node.yml` |
| Environment | *(leave empty)* |

npm requires the package to already exist on npmjs.com before a Trusted Publisher can be attached. For the very first publish, publish the initial version once from an authorized maintainer account, then configure Trusted Publishing so all subsequent releases run tokenless from GitHub Actions.

## License

[MIT](../../LICENSE) © 2026 9renpoto

<details>
<summary>日本語</summary>

# n8n-nodes-castd

[![n8n Node](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml)
[![n8n-nodes-castd カバレッジ](https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg)](https://github.com/9renpoto/castd/tree/main/packages/n8n-nodes-castd)

> `castd` プライベートポッドキャスト管理 API 向けの公式 n8n Community Node。

`n8n-nodes-castd` は、multipart HTTP リクエストの手組みやバイナリ検証スクリプトの重複管理なしに、[n8n](https://n8n.io/) ワークフローから [`castd`](../../README.md) Phase 1 管理 API 経由でプライベートポッドキャストのエピソードを管理するためのパッケージです。サーバー API の完全な仕様は [castd OpenAPI 3.1 ドキュメント](https://9renpoto.github.io/castd/) およびルートの [README](../../README.md) を参照してください。

## 目次

- [背景](#背景)
- [インストール](#インストール)
- [使い方](#使い方)
  - [Credential 設定](#credential-設定)
  - [オペレーション](#オペレーション)
- [セキュリティ](#セキュリティ)
- [コントリビュート](#コントリビュート)
- [ライセンス](#ライセンス)

## 背景

これまで `castd` を呼び出す自動化ワークフローでは、multipart HTTP リクエストの手組みやバイナリ検証スクリプトの個別管理が必要でした。本パッケージは、Phase 1 管理 API 契約を再利用可能な n8n Community Node としてまとめます。

- **モノレポ配置:** API 契約変更に追従しやすくしつつ、ルートの `go.mod` とコンテナイメージの依存ゼロ方針を維持するために `castd` と同居させています（[ADR 0005](../../docs/adr/0005-n8n-community-node-monorepo.md)）。
- **音声生成元非依存:** 音声ソース、LLM、TTS プロバイダー固有のロジックは含めません。
- **最小依存:** Node.js 標準 API と `peerDependencies` の `n8n-workflow` のみに依存します。

## インストール

### 動作要件

- Node.js `>=26.0.0`
- Community Node をサポートする n8n インスタンス（`n8nNodesApiVersion: 1`）
- n8n から到達可能な稼働中の `castd` デーモン

### 環境変数による宣言的導入

セルフホスト n8n のコンテナまたはプロセスに以下の環境変数を設定します。

```sh
N8N_COMMUNITY_PACKAGES_MANAGED_BY_ENV=true
N8N_COMMUNITY_PACKAGES=n8n-nodes-castd
```

バージョンを固定する場合:

```sh
N8N_COMMUNITY_PACKAGES_MANAGED_BY_ENV=true
N8N_COMMUNITY_PACKAGES=n8n-nodes-castd@0.1.0
```

### n8n UI から導入

1. **Settings → Community Nodes** を開きます。
2. **Install** を選択します。
3. `n8n-nodes-castd` を入力してインストールを確定します。

### npm での手動インストール

```sh
npm install n8n-nodes-castd
```

## 使い方

### Credential 設定

以下の項目で **castd API**（`castdApi`）Credential を作成します。

| 項目 | 必須 | 例 | 説明 |
| --- | --- | --- | --- |
| **Base URL** (`baseUrl`) | はい | `http://castd:8080` | クエリ文字列・フラグメントを含まない `castd` 管理 API のベース URL。末尾の `/` は自動で除去されます。 |
| **API Token** (`apiToken`) | はい | `replace-with-token` | `castd` の `CASTD_API_TOKEN` または `CASTD_API_TOKEN_FILE` で設定した Bearer トークン。 |

Credential の保存・テスト時には、認証不要の `GET /healthz` ではなく `Authorization: Bearer <token>` を付けた `GET /api/episodes` が呼ばれます。これにより、ネットワーク疎通と Bearer トークンの正当性の両方を検証できます。

### オペレーション

| Resource | Operation | HTTP リクエスト | 認証 | 説明 |
| --- | --- | --- | --- | --- |
| `Episode` | `Upsert` | `PUT /api/episodes/{id}` | Bearer | `multipart/form-data` でエピソードを作成（`201`）または冪等に置換（`200`）します。 |
| `Episode` | `List` | `GET /api/episodes` | Bearer | 全エピソードを取得（`200`）し、1 エピソードにつき 1 アイテムを出力します。 |
| `Episode` | `Get` | `GET /api/episodes/{id}` | Bearer | 単一エピソードのメタデータを取得（`200` / `404`）します。 |
| `Episode` | `Delete` | `DELETE /api/episodes/{id}` | Bearer | エピソードを削除（`204` / `404`）し、`{ deleted: true, id }` を出力します。 |
| `System` | `Health Check` | `GET /healthz` | なし | デーモンのストレージ健全性を確認（`200` `{"status":"ok"}` / `503`）します。 |

#### `Episode: Upsert` のパラメータ

| パラメータ | 必須 | デフォルト | 説明 |
| --- | --- | --- | --- |
| **Episode ID** (`episodeId`) | はい | | `..` を含まない `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` に一致する識別子（例: `ep-2026-12-15`）。 |
| **Input Binary Field** (`binaryPropertyName`) | はい | `data` | MP3 ファイルを保持する入力バイナリプロパティ名。 |
| **Title** (`title`) | はい | | エピソードタイトル（1〜500 文字）。 |
| **Additional Fields → Description** (`description`) | いいえ | `""` | エピソードの説明（最大 16,384 文字）。 |
| **Additional Fields → Published At** (`publishedAt`) | いいえ | `""` | 任意の RFC 3339 公開日時（例: `2026-12-15T05:00:00Z`）。 |
| **Additional Fields → Link** (`link`) | いいえ | `""` | 任意の `http(s)` URL（最大 2,048 文字、例: `https://example.com/notes/1`）。 |
| **Additional Fields → Explicit** (`explicit`) | いいえ | `false` | 任意の Explicit フラグ。 |

#### 事前バリデーション

`Episode: Upsert` では HTTP リクエストを送信する前に、以下をローカルで検証します。

- エピソード ID が `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` に一致し、`..` を含まないこと。
- 指定されたバイナリプロパティが存在し、空でないバッファを保持していること。
- MIME タイプが `application/json` や `text/*` ではなく、CR/LF 制御文字を含まないこと。
- `title` が空でなく 500 文字以内であり、任意の `description`・`publishedAt`・`link` が API の制限内であること。

音声 MIME タイプで送信された不正な MP3 データも、`castd` が純粋 Go で検証して HTTP `422`（`invalid_mp3`）で拒否します。

#### エラーハンドリング

- `castd` の JSON エラーエンベロープ（`{"error":{"code":"...","message":"..."}}`）は、HTTP ステータスコードとエラーコードを保持した `NodeApiError` に変換されます。
- 事前バリデーションの失敗は HTTP リクエストを送らずに `NodeOperationError` を送出します。
- **Continue On Fail** を有効にすると、失敗したアイテムは `{ error, statusCode?, code? }` を出力して後続アイテムの処理を継続します。

#### 応答例

`Episode: Upsert` および `Episode: Get` が返す応答ボディの例:

```json
{
  "id": "ep-2026-12-15",
  "title": "Daily Briefing",
  "description": "Summary of today's notes.",
  "published_at": "2026-12-15T05:00:00Z",
  "duration_seconds": 1,
  "size_bytes": 4056,
  "enclosure_url": "https://podcast.example.com/episodes/ep-2026-12-15.mp3",
  "link": "https://example.com/notes/1",
  "explicit": true,
  "created_at": "2026-12-15T05:00:00Z",
  "updated_at": "2026-12-15T05:00:00Z"
}
```

## セキュリティ

- **認証込みの Credential テスト:** `CastdApi` は認証不要の `GET /healthz` ではなく `GET /api/episodes` で接続確認を行うため、不正な Bearer トークンは設定時に即座に検出されます。
- **ヘッダーインジェクション・入力検証:** multipart のファイル名・MIME タイプで CR/LF 制御文字を拒否し、エピソード ID でパストラバーサル（`..`）を拒否します。
- **再現性のある導入:** 本番のセルフホスト運用では `N8N_COMMUNITY_PACKAGES` でバージョンを明示固定してください（例: `n8n-nodes-castd@0.1.0`）。

## コントリビュート

Issue と Pull Request を歓迎します。

- ドキュメントと GitHub 上の文章は、[AGENTS.md](../../AGENTS.md) のとおり英語本文に、初期状態で閉じた `<details>` ブロックで対応する日本語訳を付けてください。
- テストファーストで開発してください。`packages/n8n-nodes-castd/` 配下で次を実行します。

  ```sh
  npm ci
  npm run typecheck
  npm run build
  npm test
  npm run test:coverage
  npm run test:integration
  npm run pack:check
  ```

- `npm run test:integration` は `castd` バイナリを自動ビルドし（Go が必要）、`dist/` に出力された CommonJS モジュールを `test/smoke/sample.mp3` を使ってローカルの実 `castd` サーバーに対して検証します。ビルド済みバイナリを再利用する場合は次のように指定します。

  ```sh
  CASTD_BIN=/path/to/castd npm run test:integration
  ```

### リリース手順

`n8n-nodes-castd` の npm 公開は、ルートの Go / OCI コンテナリリース（`vX.Y.Z` タグ）とは分離されています。`vX.Y.Z` タグで npm 公開は走らず、`n8n-nodes-castd/vX.Y.Z` タグで Go / OCI イメージリリースは走りません。

[`.github/workflows/release-n8n-node.yml`](../../.github/workflows/release-n8n-node.yml) は `n8n-nodes-castd/v[0-9]+.[0-9]+.[0-9]+` に一致するタグのみで起動し、次を実行します。

1. タグのバージョンと `packages/n8n-nodes-castd/package.json` の `version` の一致を検証します（不一致時は公開前に失敗します）。
2. `npm ci`、`npm run typecheck`、`npm run build`、`npm test`、`npm run pack:check`（公開対象ファイルの厳密チェックを含む）、および実 `castd` 結合テスト（`npm run test:integration`）を実行します。
3. OIDC Trusted Publishing（`id-token: write`、`NODE_AUTH_TOKEN` シークレット不要）を使って `npm publish --provenance --access public` で公開します。

`packages/n8n-nodes-castd/package.json` の `version` を更新して `main` にマージしたあと、次でリリースします。

```sh
git tag n8n-nodes-castd/v0.1.0
git push origin n8n-nodes-castd/v0.1.0
```

#### 初回の npm Trusted Publishing 設定

[npmjs.com](https://www.npmjs.com/) で `n8n-nodes-castd` パッケージの **Settings → Trusted Publisher → GitHub Actions** を開き、以下を設定します。

| 項目 | 値 |
| --- | --- |
| Repository owner | `9renpoto` |
| Repository name | `castd` |
| Workflow filename | `release-n8n-node.yml` |
| Environment | *（空欄）* |

npm の仕様上、Trusted Publisher を紐付けるにはパッケージが npmjs.com 上に既に存在している必要があります。初回のみメンテナーアカウントから初期バージョンを一度公開したうえで Trusted Publishing を設定すると、以降のリリースを GitHub Actions からトークンレスで実行できます。

## ライセンス

[MIT](../../LICENSE) © 2026 9renpoto

</details>
