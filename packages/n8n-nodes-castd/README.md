# n8n-nodes-castd

[![n8n Node](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml)
[![n8n-nodes-castd Coverage](https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg)](https://github.com/9renpoto/castd/tree/main/packages/n8n-nodes-castd)

Official [n8n](https://n8n.io/) community node for the [`castd`](../../README.md) Phase 1 management API.

It manages private podcast episodes directly from n8n workflows without hand-crafted multipart HTTP requests or duplicated binary validation logic. The node is strictly agnostic to audio sources, LLMs, and text-to-speech providers.

For the full server API contract, see the [castd OpenAPI 3.1 documentation](https://9renpoto.github.io/castd/) and the root [README](../../README.md).

## Requirements

- Node.js `>=26.0.0`
- An n8n instance that supports community nodes (`n8nNodesApiVersion: 1`)
- A running `castd` daemon reachable from n8n

## Installation

### Declarative environment-managed installation (recommended for self-hosted n8n)

Set the following environment variables on your n8n container or process:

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

## Credentials: `castd API` (`castdApi`)

Create a **castd API** credential with the following fields:

| Field | Required | Example | Description |
| --- | --- | --- | --- |
| **Base URL** (`baseUrl`) | yes | `http://castd:8080` | Base URL of the `castd` management API without query strings or fragments. Trailing slashes are trimmed automatically. |
| **API Token** (`apiToken`) | yes | `replace-with-token` | Bearer token configured on `castd` via `CASTD_API_TOKEN` or `CASTD_API_TOKEN_FILE`. |

When you save or test the credential, n8n sends `GET /api/episodes` with `Authorization: Bearer <token>` rather than calling the unauthenticated `GET /healthz`. This verifies both network reachability and Bearer token validity.

## Operations

| Resource | Operation | HTTP request | Auth | Description |
| --- | --- | --- | --- | --- |
| `Episode` | `Upsert` | `PUT /api/episodes/{id}` | Bearer | Create (`201`) or idempotently replace (`200`) an episode using `multipart/form-data`. |
| `Episode` | `List` | `GET /api/episodes` | Bearer | List all episodes (`200`), emitting one n8n item per episode. |
| `Episode` | `Get` | `GET /api/episodes/{id}` | Bearer | Fetch metadata for a single episode (`200` / `404`). |
| `Episode` | `Delete` | `DELETE /api/episodes/{id}` | Bearer | Delete an episode (`204` / `404`) and emit `{ deleted: true, id }`. |
| `System` | `Health Check` | `GET /healthz` | None | Check daemon storage health (`200` `{"status":"ok"}` / `503`). |

### `Episode: Upsert` parameters

| Parameter | Required | Default | Description |
| --- | --- | --- | --- |
| **Episode ID** (`episodeId`) | yes | | Identifier matching `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` without `..` (e.g. `ep-2026-12-15`). |
| **Input Binary Field** (`binaryPropertyName`) | yes | `data` | Name of the incoming binary property containing the MP3 file. |
| **Title** (`title`) | yes | | Episode title (1 to 500 characters). |
| **Additional Fields → Description** (`description`) | no | `""` | Episode description (up to 16,384 characters). |
| **Additional Fields → Published At** (`publishedAt`) | no | `""` | Optional RFC 3339 publication timestamp (e.g. `2026-12-15T05:00:00Z`). |
| **Additional Fields → Link** (`link`) | no | `""` | Optional `http(s)` URL (up to 2,048 characters, e.g. `https://example.com/notes/1`). |
| **Additional Fields → Explicit** (`explicit`) | no | `false` | Optional explicit flag. |

### Pre-flight validation

Before sending any HTTP request for `Episode: Upsert`, the node validates inputs locally:

- The episode ID matches `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` and does not contain `..`.
- The configured binary property exists and contains a non-empty buffer.
- The binary MIME type is not `application/json`, not `text/*`, and does not contain CR/LF control characters.
- `title` is non-empty (up to 500 characters), and optional `description`, `publishedAt`, and `link` stay within API limits.

Invalid MP3 bytes sent with an audio MIME type are still validated in pure Go by `castd` and rejected with HTTP `422` (`invalid_mp3`).

### Error handling

- API errors returned in the `castd` JSON envelope (`{"error":{"code":"...","message":"..."}}`) are converted into `NodeApiError` with the HTTP status code and error code preserved.
- Pre-flight validation errors throw `NodeOperationError` without sending an HTTP request.
- When **Continue On Fail** is enabled, failed items emit `{ error, statusCode?, code? }` and processing continues with remaining items.

### Example response (`Episode: Upsert` / `Episode: Get`)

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

## Local Development and Testing

From `packages/n8n-nodes-castd/`:

```sh
npm ci
npm run typecheck
npm run build
npm test
npm run test:coverage
npm run test:integration
npm run pack:check
```

`npm run test:integration` builds the `castd` binary automatically (requires Go) and exercises the compiled CommonJS outputs in `dist/` against a live local `castd` instance using `test/smoke/sample.mp3`. To reuse a prebuilt binary instead:

```sh
CASTD_BIN=/path/to/castd npm run test:integration
```

## License

[MIT](../../LICENSE) © 2026 9renpoto

<details>
<summary>日本語</summary>

# n8n-nodes-castd

[![n8n Node](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml)
[![n8n-nodes-castd カバレッジ](https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg)](https://github.com/9renpoto/castd/tree/main/packages/n8n-nodes-castd)

[`castd`](../../README.md) Phase 1 管理 API 向けの公式 [n8n](https://n8n.io/) Community Node です。

n8n ワークフローから multipart HTTP リクエストを手組みしたりバイナリ検証スクリプトを重複管理したりすることなく、プライベートポッドキャストのエピソードを直接管理できます。本ノードは音声生成元・LLM・TTS プロバイダーに依存しません。

サーバー API の完全な仕様は [castd OpenAPI 3.1 ドキュメント](https://9renpoto.github.io/castd/) およびルートの [README](../../README.md) を参照してください。

## 動作要件

- Node.js `>=26.0.0`
- Community Node をサポートする n8n インスタンス（`n8nNodesApiVersion: 1`）
- n8n から到達可能な稼働中の `castd` デーモン

## インストール

### 環境変数による宣言的導入（セルフホスト n8n 推奨）

n8n のコンテナまたはプロセスに以下の環境変数を設定します。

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

## Credential: `castd API`（`castdApi`）

以下の項目で **castd API** Credential を作成します。

| 項目 | 必須 | 例 | 説明 |
| --- | --- | --- | --- |
| **Base URL** (`baseUrl`) | はい | `http://castd:8080` | クエリ文字列・フラグメントを含まない `castd` 管理 API のベース URL。末尾の `/` は自動で除去されます。 |
| **API Token** (`apiToken`) | はい | `replace-with-token` | `castd` の `CASTD_API_TOKEN` または `CASTD_API_TOKEN_FILE` で設定した Bearer トークン。 |

Credential の保存・テスト時には、認証不要の `GET /healthz` ではなく `Authorization: Bearer <token>` を付けた `GET /api/episodes` が呼ばれます。これにより、ネットワーク疎通と Bearer トークンの正当性の両方を検証できます。

## オペレーション

| Resource | Operation | HTTP リクエスト | 認証 | 説明 |
| --- | --- | --- | --- | --- |
| `Episode` | `Upsert` | `PUT /api/episodes/{id}` | Bearer | `multipart/form-data` でエピソードを作成（`201`）または冪等に置換（`200`）します。 |
| `Episode` | `List` | `GET /api/episodes` | Bearer | 全エピソードを取得（`200`）し、1 エピソードにつき 1 アイテムを出力します。 |
| `Episode` | `Get` | `GET /api/episodes/{id}` | Bearer | 単一エピソードのメタデータを取得（`200` / `404`）します。 |
| `Episode` | `Delete` | `DELETE /api/episodes/{id}` | Bearer | エピソードを削除（`204` / `404`）し、`{ deleted: true, id }` を出力します。 |
| `System` | `Health Check` | `GET /healthz` | なし | デーモンのストレージ健全性を確認（`200` `{"status":"ok"}` / `503`）します。 |

### `Episode: Upsert` のパラメータ

| パラメータ | 必須 | デフォルト | 説明 |
| --- | --- | --- | --- |
| **Episode ID** (`episodeId`) | はい | | `..` を含まない `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` に一致する識別子（例: `ep-2026-12-15`）。 |
| **Input Binary Field** (`binaryPropertyName`) | はい | `data` | MP3 ファイルを保持する入力バイナリプロパティ名。 |
| **Title** (`title`) | はい | | エピソードタイトル（1〜500 文字）。 |
| **Additional Fields → Description** (`description`) | いいえ | `""` | エピソードの説明（最大 16,384 文字）。 |
| **Additional Fields → Published At** (`publishedAt`) | いいえ | `""` | 任意の RFC 3339 公開日時（例: `2026-12-15T05:00:00Z`）。 |
| **Additional Fields → Link** (`link`) | いいえ | `""` | 任意の `http(s)` URL（最大 2,048 文字、例: `https://example.com/notes/1`）。 |
| **Additional Fields → Explicit** (`explicit`) | いいえ | `false` | 任意の Explicit フラグ。 |

### 事前バリデーション

`Episode: Upsert` では HTTP リクエストを送信する前に、以下をローカルで検証します。

- エピソード ID が `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` に一致し、`..` を含まないこと。
- 指定されたバイナリプロパティが存在し、空でないバッファを保持していること。
- MIME タイプが `application/json` や `text/*` ではなく、CR/LF 制御文字を含まないこと。
- `title` が空でなく 500 文字以内であり、任意の `description`・`publishedAt`・`link` が API の制限内であること。

音声 MIME タイプで送信された不正な MP3 データも、`castd` が純粋 Go で検証して HTTP `422`（`invalid_mp3`）で拒否します。

### エラーハンドリング

- `castd` の JSON エラーエンベロープ（`{"error":{"code":"...","message":"..."}}`）は、HTTP ステータスコードとエラーコードを保持した `NodeApiError` に変換されます。
- 事前バリデーションの失敗は HTTP リクエストを送らずに `NodeOperationError` を送出します。
- **Continue On Fail** を有効にすると、失敗したアイテムは `{ error, statusCode?, code? }` を出力して後続アイテムの処理を継続します。

### 応答例（`Episode: Upsert` / `Episode: Get`）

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

## ローカル開発とテスト

`packages/n8n-nodes-castd/` 配下で実行します。

```sh
npm ci
npm run typecheck
npm run build
npm test
npm run test:coverage
npm run test:integration
npm run pack:check
```

`npm run test:integration` は `castd` バイナリを自動ビルドし（Go が必要）、`dist/` に出力された CommonJS モジュールを `test/smoke/sample.mp3` を使ってローカルの実 `castd` サーバーに対して検証します。ビルド済みバイナリを再利用する場合は次のように指定します。

```sh
CASTD_BIN=/path/to/castd npm run test:integration
```

## ライセンス

[MIT](../../LICENSE) © 2026 9renpoto

</details>
