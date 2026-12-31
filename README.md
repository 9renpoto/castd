# castd

[![CI](https://github.com/9renpoto/castd/actions/workflows/ci.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/ci.yml)
[![n8n Node](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml)
[![castd Coverage](https://9renpoto.github.io/castd/coverage.svg)](https://github.com/9renpoto/castd)
[![n8n-nodes-castd Coverage](https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg)](https://github.com/9renpoto/castd/tree/main/packages/n8n-nodes-castd)

> A lightweight, API-only daemon that publishes private podcast RSS feeds from uploaded MP3 files.

`castd` accepts an MP3 file and its metadata over HTTP, validates the audio and measures its duration in pure Go, and atomically writes `episodes/{id}.mp3` and a podcast-ready `feed.xml` into a data directory. It has no web UI and no dependency on how the audio was produced. A separate read-only web server such as Nginx or Caddy serves the files to podcast clients.
The Japanese reading of castd is **キャストディー**.

## Table of Contents

- [Background](#background)
- [Install](#install)
- [Usage](#usage)
  - [Docker Compose](#docker-compose)
  - [Configuration](#configuration)
  - [HTTP API](#http-api)
  - [API reference](#api-reference)
  - [n8n community node](#n8n-community-node)
  - [Serving the feed](#serving-the-feed)
- [Security](#security)
- [Contributing](#contributing)
- [License](#license)

## Background

Private podcast feeds are usually hand-built or tied to a hosting service. `castd` does one job: turn "an MP3 plus metadata" into a standards-compliant private feed, and stay out of everything else.

- **Audio-source agnostic.** Recordings, text-to-speech and automation pipelines all look the same to `castd`.
- **Pure Go, standard library first.** MP3 validation and `<itunes:duration>` are computed without `ffprobe` ([ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md)). Runtime dependencies in `go.mod` stay at zero; the OpenAPI 3.1 specification is generated at build time from `swag` v2 annotations ([ADR 0004](docs/adr/0004-swag-generated-openapi.md)).
- **Safe for a read-only static server.** Every file is written to a staging area on the same filesystem and moved into place with an atomic rename, so a reader never sees a partial file ([ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)).
- **API only.** TLS, HTTP Basic authentication and Byte-Range delivery belong to the front web server ([ADR 0003](docs/adr/0003-management-api-and-static-server-separation.md)).

The feed is marked private with `<itunes:block>yes</itunes:block>` and `<podcast:locked>yes</podcast:locked>`. Domain terms are defined in the [glossary](GLOSSARY.md).

Out of scope for Phase 1: a management web UI, automatic removal of old episodes, and multiple channels. The data layout leaves room for the last two.

## Install

### Container image

Multi-architecture (`linux/amd64`, `linux/arm64`) OCI images are built for `ghcr.io/9renpoto/castd` on SemVer tags (`vX.Y.Z`, `vX.Y`, `vX`, `latest`) with Buildx SBOM and build provenance attestations (`actions/attest-build-provenance`).

To build the hardened distroless image locally from source:

```sh
docker build -t castd:local .
```

### From source with Go

Build from source with Go (see [go.mod](go.mod) for the required version):

```sh
go install github.com/9renpoto/castd/cmd/castd@latest
```

or from a clone:

```sh
git clone https://github.com/9renpoto/castd.git
cd castd
go build -o castd ./cmd/castd
```

## Usage

Run the daemon with the required environment variables (see [Configuration](#configuration)):

```sh
castd
```

Print the version and exit:

```sh
castd --version
```

### Docker Compose

Start `castd` (`http://127.0.0.1:8080`, running with `read_only: true`, UID/GID `65532:65532`, `cap_drop: [ALL]`, and `no-new-privileges:true`) paired with a read-only Nginx static server (`http://127.0.0.1:8081`) via [compose.yaml](compose.yaml) and [test/smoke/nginx.conf](test/smoke/nginx.conf):

```sh
docker compose up --build
```

Run the automated end-to-end smoke test suite (Hurl):

```sh
docker compose --profile smoke up --build --abort-on-container-exit --exit-code-from smoke
docker compose --profile smoke down -v
```

### Configuration

`castd` is configured with environment variables.

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `CASTD_PUBLIC_BASE_URL` | yes | | Public `http(s)` base URL of the static server. A trailing `/` is removed. A query string or fragment is rejected. |
| `CASTD_PODCAST_TITLE` | yes | | Feed title. |
| `CASTD_PODCAST_DESCRIPTION` | yes | | Feed description. |
| `CASTD_API_TOKEN` | one of | | Bearer token for the management API. |
| `CASTD_API_TOKEN_FILE` | one of | | Path to a file containing the token. Surrounding whitespace is trimmed. Mutually exclusive with `CASTD_API_TOKEN`. |
| `CASTD_ALLOW_UNAUTHENTICATED` | no | `false` | Must be `true` to run without a token. |
| `CASTD_DATA_DIR` | no | `/data` | Directory for `feed.xml`, `episodes/` and `.castd/`. |
| `CASTD_LISTEN_ADDR` | no | `0.0.0.0:8080` | HTTP listen address. |
| `CASTD_MAX_UPLOAD_BYTES` | no | `268435456` | Maximum upload size (256 MiB). |
| `CASTD_PODCAST_LANGUAGE` | no | `en` | Feed `<language>`. |
| `CASTD_PODCAST_LINK` | no | `CASTD_PUBLIC_BASE_URL` | Feed `<link>`. |
| `CASTD_PODCAST_AUTHOR` | no | | `<itunes:author>`. |
| `CASTD_PODCAST_IMAGE_URL` | no | | Cover image for `<itunes:image>`. |
| `CASTD_PODCAST_EXPLICIT` | no | `false` | `<itunes:explicit>` for the channel. |

### HTTP API

| Method and path | Auth | Status | Purpose |
| --- | --- | --- | --- |
| `GET /healthz` | no | `200` (`{"status":"ok"}`) / `503` | Health check. |
| `PUT /api/episodes/{id}` | Bearer | `201` (created) / `200` (updated) | Create or idempotently replace an episode (`multipart/form-data`). |
| `GET /api/episodes` | Bearer | `200` | List episodes. |
| `GET /api/episodes/{id}` | Bearer | `200` / `404` | Show one episode. |
| `DELETE /api/episodes/{id}` | Bearer | `204` / `404` | Delete an episode. |

- Episode `{id}` must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` without `..`.
- `PUT /api/episodes/{id}` multipart fields: `audio` (required MP3 file), `title` (required, up to 500 characters), `description` (optional, up to 16,384 characters), `published_at` (optional RFC 3339 timestamp), `link` (optional `http(s)` URL up to 2,048 characters), and `explicit` (optional `true` or `false`).
- Authentication failures under `/api/` and errors from the listed endpoints return a JSON envelope: `{"error":{"code":"...","message":"..."}}`. Unmatched routes or methods fall through to Go's `http.ServeMux` plain-text `404`/`405` responses.

```sh
curl -X PUT "http://127.0.0.1:8080/api/episodes/ep-2026-12-15" \
  -H "Authorization: Bearer $CASTD_API_TOKEN" \
  -F "audio=@episode.mp3;type=audio/mpeg" \
  -F "title=Daily Briefing" \
  -F "description=Summary of today's notes." \
  -F "published_at=2026-12-15T05:00:00Z"

curl -H "Authorization: Bearer $CASTD_API_TOKEN" \
  "http://127.0.0.1:8080/api/episodes/ep-2026-12-15"

curl -X DELETE -H "Authorization: Bearer $CASTD_API_TOKEN" \
  "http://127.0.0.1:8080/api/episodes/ep-2026-12-15"
```

### API reference

The OpenAPI 3.1 specification is generated from `swag` v2 annotations in `cmd/castd` and `internal/api` via `go generate ./internal/api` into `public/openapi.yaml` (not committed). CI regenerates it, validates it with Redocly, and publishes the generated static documentation to GitHub Pages alongside the coverage badge:

- Rendered documentation: <https://9renpoto.github.io/castd/>
- Raw specification: <https://9renpoto.github.io/castd/openapi.yaml>

### n8n community node

[`packages/n8n-nodes-castd/`](packages/n8n-nodes-castd/README.md) provides the official n8n community node (`n8n-nodes-castd`) covering all Phase 1 management API operations (`Episode: Upsert`, `List`, `Get`, `Delete`, and `System: Health Check`) with pre-flight binary validation and authenticated `CastdApi` credential testing.

### Serving the feed

Mount the data directory read-only into a static web server, deny every path that starts with a dot so `.castd/` is never exposed, and enable Byte-Range responses for podcast clients. See [compose.yaml](compose.yaml) and [test/smoke/nginx.conf](test/smoke/nginx.conf) for a minimal read-only Nginx setup (`location ~ /\. { deny all; }` and Byte-Range support). In production deployments, add TLS termination and HTTP Basic authentication in front of the static server.

[`examples/nginx/`](examples/nginx/README.md) is a reference deployment with HTTP Basic authentication, Byte-Range delivery, `.castd/` blocking, and a hardened `castd` container.

## Security

- The management API requires a Bearer token. `castd` refuses to start without one unless `CASTD_ALLOW_UNAUTHENTICATED=true` is set.
- `.castd/` holds internal state and staging files. Never serve it publicly.
- Container runtime: built on `gcr.io/distroless/static-debian12:nonroot` running as UID/GID `65532:65532`, supporting `readOnlyRootFilesystem: true`, `cap_drop: [ALL]`, `no-new-privileges`, and only `CASTD_DATA_DIR` writable.

## Contributing

Issues and pull requests are welcome.

- Write documentation and GitHub text in English with a matching Japanese translation in a closed `<details>` block, as described in [AGENTS.md](AGENTS.md).
- Develop test-first. Before opening a pull request, run:

  ```sh
  gofmt -s -l .
  go vet ./...
  go test -race ./...
  go generate ./internal/api
  npx --yes @redocly/cli@2.95.0 lint public/openapi.yaml
  docker compose --profile smoke up --build --abort-on-container-exit --exit-code-from smoke
  ```

  For changes under `packages/n8n-nodes-castd/`:

  ```sh
  cd packages/n8n-nodes-castd
  npm run typecheck
  npm run test:coverage
  npm run test:integration
  npm run pack:check
  ```

- CI generates `public/openapi.yaml` and publishes the `castd` coverage badge (`https://9renpoto.github.io/castd/coverage.svg`), the `n8n-nodes-castd` coverage badge (`https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg`), and the generated API documentation (`https://9renpoto.github.io/castd/`) to GitHub Pages. In the repository settings, set **Pages → Source** to **GitHub Actions**.

## License

[MIT](LICENSE) © 2026 9renpoto

<details>
<summary>日本語</summary>

# castd

[![CI](https://github.com/9renpoto/castd/actions/workflows/ci.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/ci.yml)
[![n8n Node](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/n8n-node.yml)
[![castd カバレッジ](https://9renpoto.github.io/castd/coverage.svg)](https://github.com/9renpoto/castd)
[![n8n-nodes-castd カバレッジ](https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg)](https://github.com/9renpoto/castd/tree/main/packages/n8n-nodes-castd)

> アップロードされた MP3 からプライベートなポッドキャスト RSS フィードを配信する、軽量な API 専用デーモン。

`castd` は HTTP で MP3 ファイルとメタデータを受け取り、音声の検証と再生時間の計測を純粋 Go で行い、`episodes/{id}.mp3` とポッドキャスト用 `feed.xml` をデータディレクトリへ原子的に書き出します。管理 Web UI はなく、音声の生成方法にも依存しません。クライアントへの配信は Nginx や Caddy などの読み取り専用 Web サーバーが担います。

## 目次

- [背景](#背景)
- [インストール](#インストール)
- [使い方](#使い方)
  - [Docker Compose での動作確認](#docker-compose-での動作確認)
  - [設定](#設定)
  - [HTTP API](#http-api-1)
  - [API リファレンス](#api-リファレンス)
  - [n8n Community Node](#n8n-community-node-1)
  - [フィードの配信](#フィードの配信)
- [セキュリティ](#セキュリティ)
- [コントリビュート](#コントリビュート)
- [ライセンス](#ライセンス)

## 背景

プライベートなポッドキャストフィードは、手作業で作るか配信サービスに依存するのが一般的です。`castd` は「MP3 とメタデータ」から標準準拠のプライベートフィードを作る、という 1 つの仕事だけを行います。

- **音声の生成元に依存しません。** 録音、音声合成、自動化パイプラインのどれでも、`castd` からは同じに見えます。
- **純粋 Go・標準ライブラリ中心。** MP3 の検証と `<itunes:duration>` は `ffprobe` なしで計算します（[ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md)）。`go.mod` の実行時依存はゼロのまま維持し、OpenAPI 3.1 仕様はビルド時に `swag` v2 アノテーションから生成します（[ADR 0004](docs/adr/0004-swag-generated-openapi.md)）。
- **読み取り専用の静的サーバーと安全に併用できます。** すべてのファイルを同一ファイルシステム上のステージング領域に書いてから原子的にリネームするため、読み取り側が書きかけのファイルを見ることはありません（[ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)）。
- **API 専用です。** TLS、HTTP Basic 認証、Byte-Range 配信は前段の Web サーバーの責務です（[ADR 0003](docs/adr/0003-management-api-and-static-server-separation.md)）。

フィードは `<itunes:block>yes</itunes:block>` と `<podcast:locked>yes</podcast:locked>` で非公開として扱われます。用語は[用語集](GLOSSARY.md)で定義しています。

Phase 1 の対象外: 管理 Web UI、古いエピソードの自動削除、複数チャンネル。後者 2 つは、データ構造で将来の拡張余地を残しています。

## インストール

### コンテナイメージ

マルチアーキテクチャ（`linux/amd64`、`linux/arm64`）の OCI イメージは、SemVer タグ（`vX.Y.Z`、`vX.Y`、`vX`、`latest`）を契機に Buildx SBOM およびビルドプロヴェナンス Attestation（`actions/attest-build-provenance`）付きで `ghcr.io/9renpoto/castd` 向けにビルド・公開されます。

ソースから堅牢化 distroless イメージをローカルビルドするには次を実行します:

```sh
docker build -t castd:local .
```

### Go でソースからビルド

Go でソースからビルドします（必要なバージョンは [go.mod](go.mod) を参照）。

```sh
go install github.com/9renpoto/castd/cmd/castd@latest
```

またはクローンからビルドします。

```sh
git clone https://github.com/9renpoto/castd.git
cd castd
go build -o castd ./cmd/castd
```

## 使い方

必須の環境変数（[設定](#設定)を参照）を指定してデーモンを起動します:

```sh
castd
```

バージョンを表示して終了します:

```sh
castd --version
```

### Docker Compose での動作確認

[compose.yaml](compose.yaml) と [test/smoke/nginx.conf](test/smoke/nginx.conf) を使い、`castd`（`http://127.0.0.1:8080`、`read_only: true`、UID/GID `65532:65532`、`cap_drop: [ALL]`、`no-new-privileges:true`）と読み取り専用 Nginx 静的配信サーバー（`http://127.0.0.1:8081`）を起動できます:

```sh
docker compose up --build
```

Hurl による自動エンドツーエンドスモークテストを実行するには次を使います:

```sh
docker compose --profile smoke up --build --abort-on-container-exit --exit-code-from smoke
docker compose --profile smoke down -v
```

### 設定

`castd` は環境変数で設定します。

| 変数 | 必須 | デフォルト | 説明 |
| --- | --- | --- | --- |
| `CASTD_PUBLIC_BASE_URL` | はい | | 静的配信サーバーの公開 `http(s)` ベース URL。末尾の `/` は除去されます。クエリ文字列とフラグメントは拒否されます。 |
| `CASTD_PODCAST_TITLE` | はい | | フィードのタイトル。 |
| `CASTD_PODCAST_DESCRIPTION` | はい | | フィードの説明。 |
| `CASTD_API_TOKEN` | どちらか一方 | | 管理 API 用の Bearer トークン。 |
| `CASTD_API_TOKEN_FILE` | どちらか一方 | | トークンを格納したファイルのパス。前後の空白は除去されます。`CASTD_API_TOKEN` とは同時に指定できません。 |
| `CASTD_ALLOW_UNAUTHENTICATED` | いいえ | `false` | トークンなしで起動するには `true` が必要です。 |
| `CASTD_DATA_DIR` | いいえ | `/data` | `feed.xml`、`episodes/`、`.castd/` を置くディレクトリ。 |
| `CASTD_LISTEN_ADDR` | いいえ | `0.0.0.0:8080` | HTTP の待ち受けアドレス。 |
| `CASTD_MAX_UPLOAD_BYTES` | いいえ | `268435456` | アップロードサイズの上限（256 MiB）。 |
| `CASTD_PODCAST_LANGUAGE` | いいえ | `en` | フィードの `<language>`。 |
| `CASTD_PODCAST_LINK` | いいえ | `CASTD_PUBLIC_BASE_URL` | フィードの `<link>`。 |
| `CASTD_PODCAST_AUTHOR` | いいえ | | `<itunes:author>`。 |
| `CASTD_PODCAST_IMAGE_URL` | いいえ | | `<itunes:image>` 用のカバー画像。 |
| `CASTD_PODCAST_EXPLICIT` | いいえ | `false` | チャンネルの `<itunes:explicit>`。 |

### HTTP API

| メソッドとパス | 認証 | ステータス | 目的 |
| --- | --- | --- | --- |
| `GET /healthz` | なし | `200`（`{"status":"ok"}`）/ `503` | ヘルスチェック。 |
| `PUT /api/episodes/{id}` | Bearer | `201`（作成）/ `200`（更新） | エピソードの作成、または冪等な置換（`multipart/form-data`）。 |
| `GET /api/episodes` | Bearer | `200` | エピソード一覧。 |
| `GET /api/episodes/{id}` | Bearer | `200` / `404` | エピソード 1 件の取得。 |
| `DELETE /api/episodes/{id}` | Bearer | `204` / `404` | エピソードの削除。 |

- エピソード `{id}` は `..` を含まず `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` に一致する必要があります。
- `PUT /api/episodes/{id}` の multipart フィールド: `audio`（必須 MP3 ファイル）、`title`（必須・500 文字以内）、`description`（任意・16,384 文字以内）、`published_at`（任意・RFC 3339 タイムスタンプ）、`link`（任意・2,048 文字以内の `http(s)` URL）、`explicit`（任意・`true` または `false`）。
- `/api/` 配下の認証失敗および上記エンドポイントのハンドラーエラーは JSON 形式 `{"error":{"code":"...","message":"..."}}` を返します。未登録のパスや未許可メソッドは Go の `http.ServeMux` によるプレーンテキストの `404` / `405` 応答になります。

```sh
curl -X PUT "http://127.0.0.1:8080/api/episodes/ep-2026-12-15" \
  -H "Authorization: Bearer $CASTD_API_TOKEN" \
  -F "audio=@episode.mp3;type=audio/mpeg" \
  -F "title=Daily Briefing" \
  -F "description=Summary of today's notes." \
  -F "published_at=2026-12-15T05:00:00Z"

curl -H "Authorization: Bearer $CASTD_API_TOKEN" \
  "http://127.0.0.1:8080/api/episodes/ep-2026-12-15"

curl -X DELETE -H "Authorization: Bearer $CASTD_API_TOKEN" \
  "http://127.0.0.1:8080/api/episodes/ep-2026-12-15"
```

### API リファレンス

OpenAPI 3.1 仕様は `cmd/castd` と `internal/api` の `swag` v2 アノテーションから `go generate ./internal/api` で `public/openapi.yaml` に生成します（コミットしません）。CI が再生成して Redocly で検証し、静的ドキュメントをカバレッジバッジと並べて GitHub Pages へ公開します。

- レンダリング済みドキュメント: <https://9renpoto.github.io/castd/>
- 生の仕様: <https://9renpoto.github.io/castd/openapi.yaml>

### n8n Community Node

[`packages/n8n-nodes-castd/`](packages/n8n-nodes-castd/README.md) では、Phase 1 管理 API の全オペレーション（`Episode: Upsert`、`List`、`Get`、`Delete`、`System: Health Check`）に対応し、事前バイナリ検証と認証込みの `CastdApi` Credential テストを備えた公式 n8n Community Node（`n8n-nodes-castd`）を提供しています。

### フィードの配信

データディレクトリを読み取り専用で静的 Web サーバーにマウントし、`.castd/` が公開されないようドットで始まるパスをすべて拒否したうえで、ポッドキャストクライアント向けに Byte-Range 配信を有効にしてください。最小構成の読み取り専用 Nginx 設定例（`location ~ /\. { deny all; }` および Byte-Range 対応）は [compose.yaml](compose.yaml) と [test/smoke/nginx.conf](test/smoke/nginx.conf) を参照してください。本番運用では、静的サーバーの前段で TLS 終端および HTTP Basic 認証も組み合わせてください。

[`examples/nginx/`](examples/nginx/README.md) は、HTTP Basic 認証、Byte-Range 配信、`.castd/` 遮断、および堅牢化した `castd` コンテナを備えたリファレンスデプロイです。

## セキュリティ

- 管理 API は Bearer トークンを必要とします。`CASTD_ALLOW_UNAUTHENTICATED=true` を設定しない限り、トークンなしでは起動しません。
- `.castd/` には内部状態とステージングファイルが入ります。公開しないでください。
- コンテナ実行環境: `gcr.io/distroless/static-debian12:nonroot` 上で UID/GID `65532:65532` として動作し、`readOnlyRootFilesystem: true`、`cap_drop: [ALL]`、`no-new-privileges`、および `CASTD_DATA_DIR` のみ書き込み可能な構成に対応しています。

## コントリビュート

Issue と Pull Request を歓迎します。

- ドキュメントと GitHub 上の文章は、[AGENTS.md](AGENTS.md) のとおり英語本文に、初期状態で閉じた `<details>` ブロックで対応する日本語訳を付けてください。
- テストファーストで開発してください。Pull Request を出す前に次を実行します。

  ```sh
  gofmt -s -l .
  go vet ./...
  go test -race ./...
  go generate ./internal/api
  npx --yes @redocly/cli@2.95.0 lint public/openapi.yaml
  docker compose --profile smoke up --build --abort-on-container-exit --exit-code-from smoke
  ```

  `packages/n8n-nodes-castd/` を変更した場合は以下も実行します。

  ```sh
  cd packages/n8n-nodes-castd
  npm run typecheck
  npm run test:coverage
  npm run test:integration
  npm run pack:check
  ```

- CI は `public/openapi.yaml` を生成し、`castd` カバレッジバッジ（`https://9renpoto.github.io/castd/coverage.svg`）、`n8n-nodes-castd` カバレッジバッジ（`https://9renpoto.github.io/castd/packages/n8n-nodes-castd/coverage.svg`）、および生成した API ドキュメント（`https://9renpoto.github.io/castd/`）を GitHub Pages へ公開します。リポジトリ設定で **Pages → Source** を **GitHub Actions** にしてください。

## ライセンス

[MIT](LICENSE) © 2026 9renpoto

</details>
