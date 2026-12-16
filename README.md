# castd

[![standard-readme compliant](https://img.shields.io/badge/readme%20style-standard-brightgreen.svg?style=flat-square)](https://github.com/RichardLitt/standard-readme)
[![CI](https://github.com/9renpoto/castd/actions/workflows/ci.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/ci.yml)
[![Coverage](https://9renpoto.github.io/castd/coverage.svg)](https://github.com/9renpoto/castd)

> A lightweight, API-only daemon that publishes private podcast RSS feeds from uploaded MP3 files.

`castd` accepts an MP3 file and its metadata over HTTP, validates the audio and measures its duration in pure Go, and atomically writes `episodes/{id}.mp3` and a podcast-ready `feed.xml` into a data directory. It has no web UI and no dependency on how the audio was produced. A separate read-only web server such as Nginx or Caddy serves the files to podcast clients.

> [!WARNING]
> **Status: under development.** The configuration loader, MP3 validator and RSS generator are implemented. The storage layer, HTTP API, container image, OpenAPI documentation and Nginx example are still pending. Progress is tracked in [#4](https://github.com/9renpoto/castd/issues/4) and its sub-issues ([#9](https://github.com/9renpoto/castd/issues/9)–[#12](https://github.com/9renpoto/castd/issues/12)). Running `castd` without flags does not start a server yet.

## Table of Contents

- [Background](#background)
- [Install](#install)
- [Usage](#usage)
  - [Configuration](#configuration)
  - [Planned HTTP API](#planned-http-api)
  - [Serving the feed](#serving-the-feed)
- [Security](#security)
- [Contributing](#contributing)
- [License](#license)

## Background

Private podcast feeds are usually hand-built or tied to a hosting service. `castd` does one job: turn "an MP3 plus metadata" into a standards-compliant private feed, and stay out of everything else.

- **Audio-source agnostic.** Recordings, text-to-speech and automation pipelines all look the same to `castd`.
- **Pure Go, standard library first.** MP3 validation and `<itunes:duration>` are computed without `ffprobe` ([ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md)).
- **Safe for a read-only static server.** Every file is written to a staging area on the same filesystem and moved into place with an atomic rename, so a reader never sees a partial file ([ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)).
- **API only.** TLS, HTTP Basic authentication and Byte-Range delivery belong to the front web server ([ADR 0003](docs/adr/0003-management-api-and-static-server-separation.md)).

The feed is marked private with `<itunes:block>yes</itunes:block>` and `<podcast:locked>yes</podcast:locked>`. Domain terms are defined in the [glossary](GLOSSARY.md).

Out of scope for Phase 1: a management web UI, automatic removal of old episodes, and multiple channels. The data layout leaves room for the last two.

## Install

No release or container image is published yet. Build from source with Go (see [go.mod](go.mod) for the required version):

```sh
go install github.com/9renpoto/castd/cmd/castd@latest
```

or from a clone:

```sh
git clone https://github.com/9renpoto/castd.git
cd castd
go build -o castd ./cmd/castd
```

A multi-architecture (`linux/amd64`, `linux/arm64`) OCI image at `ghcr.io/9renpoto/castd` is planned in [#11](https://github.com/9renpoto/castd/issues/11).

## Usage

```sh
castd --version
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

### Planned HTTP API

> [!NOTE]
> Not implemented yet ([#10](https://github.com/9renpoto/castd/issues/10)). The contract below is the Phase 1 design.

| Method and path | Auth | Purpose |
| --- | --- | --- |
| `GET /healthz` | no | Health check. |
| `PUT /api/episodes/{id}` | Bearer | Create or idempotently replace an episode (`multipart/form-data`). |
| `GET /api/episodes` | Bearer | List episodes. |
| `GET /api/episodes/{id}` | Bearer | Show one episode. |
| `DELETE /api/episodes/{id}` | Bearer | Delete an episode. |

```sh
curl -X PUT "http://localhost:8080/api/episodes/ep-2026-12-15" \
  -H "Authorization: Bearer $CASTD_API_TOKEN" \
  -F "audio=@episode.mp3;type=audio/mpeg" \
  -F "title=Daily Briefing" \
  -F "description=Summary of today's notes." \
  -F "published_at=2026-12-15T05:00:00Z"
```

### Serving the feed

Mount the data directory read-only into a static web server, add HTTP Basic authentication and Byte-Range support for your podcast client, and deny every path that starts with a dot so `.castd/` is never exposed. A reference Nginx setup is planned in [#12](https://github.com/9renpoto/castd/issues/12).

## Security

- The management API requires a Bearer token. `castd` refuses to start without one unless `CASTD_ALLOW_UNAUTHENTICATED=true` is set.
- `.castd/` holds internal state and staging files. Never serve it publicly.
- Design target: run as a non-root user with a read-only root filesystem and only the data directory writable.

## Contributing

Issues and pull requests are welcome.

- Write documentation and GitHub text in English with a matching Japanese translation in a closed `<details>` block, as described in [AGENTS.md](AGENTS.md).
- Develop test-first. Before opening a pull request, run:

  ```sh
  gofmt -s -l .
  go vet ./...
  go test -race ./...
  ```

- The coverage badge is generated by octocov in CI and published to GitHub Pages at `https://9renpoto.github.io/castd/coverage.svg`. In the repository settings, set **Pages → Source** to **GitHub Actions**.

## License

[MIT](LICENSE) © 2026 9renpoto

<details>
<summary>日本語</summary>

# castd

[![standard-readme compliant](https://img.shields.io/badge/readme%20style-standard-brightgreen.svg?style=flat-square)](https://github.com/RichardLitt/standard-readme)
[![CI](https://github.com/9renpoto/castd/actions/workflows/ci.yml/badge.svg)](https://github.com/9renpoto/castd/actions/workflows/ci.yml)
[![カバレッジ](https://9renpoto.github.io/castd/coverage.svg)](https://github.com/9renpoto/castd)

> アップロードされた MP3 からプライベートなポッドキャスト RSS フィードを配信する、軽量な API 専用デーモン。

`castd` は HTTP で MP3 ファイルとメタデータを受け取り、音声の検証と再生時間の計測を純粋 Go で行い、`episodes/{id}.mp3` とポッドキャスト用 `feed.xml` をデータディレクトリへ原子的に書き出します。管理 Web UI はなく、音声の生成方法にも依存しません。クライアントへの配信は Nginx や Caddy などの読み取り専用 Web サーバーが担います。

> [!WARNING]
> **ステータス: 開発中。** 設定ローダー、MP3 バリデーター、RSS ジェネレーターは実装済みです。ストレージ層、HTTP API、コンテナイメージ、OpenAPI ドキュメント、Nginx 例は未実装です。進捗は [#4](https://github.com/9renpoto/castd/issues/4) と配下の Sub-issues（[#9](https://github.com/9renpoto/castd/issues/9)〜[#12](https://github.com/9renpoto/castd/issues/12)）で管理しています。フラグなしで `castd` を実行しても、まだサーバーは起動しません。

## 目次

- [背景](#背景)
- [インストール](#インストール)
- [使い方](#使い方)
  - [設定](#設定)
  - [予定している HTTP API](#予定している-http-api)
  - [フィードの配信](#フィードの配信)
- [セキュリティ](#セキュリティ)
- [コントリビュート](#コントリビュート)
- [ライセンス](#ライセンス)

## 背景

プライベートなポッドキャストフィードは、手作業で作るか配信サービスに依存するのが一般的です。`castd` は「MP3 とメタデータ」から標準準拠のプライベートフィードを作る、という 1 つの仕事だけを行います。

- **音声の生成元に依存しません。** 録音、音声合成、自動化パイプラインのどれでも、`castd` からは同じに見えます。
- **純粋 Go・標準ライブラリ中心。** MP3 の検証と `<itunes:duration>` は `ffprobe` なしで計算します（[ADR 0001](docs/adr/0001-go-stdlib-and-pure-go-mp3.md)）。
- **読み取り専用の静的サーバーと安全に併用できます。** すべてのファイルを同一ファイルシステム上のステージング領域に書いてから原子的にリネームするため、読み取り側が書きかけのファイルを見ることはありません（[ADR 0002](docs/adr/0002-single-json-state-and-atomic-staging.md)）。
- **API 専用です。** TLS、HTTP Basic 認証、Byte-Range 配信は前段の Web サーバーの責務です（[ADR 0003](docs/adr/0003-management-api-and-static-server-separation.md)）。

フィードは `<itunes:block>yes</itunes:block>` と `<podcast:locked>yes</podcast:locked>` で非公開として扱われます。用語は[用語集](GLOSSARY.md)で定義しています。

Phase 1 の対象外: 管理 Web UI、古いエピソードの自動削除、複数チャンネル。後者 2 つは、データ構造で将来の拡張余地を残しています。

## インストール

リリースやコンテナイメージはまだ公開されていません。Go でソースからビルドしてください（必要なバージョンは [go.mod](go.mod) を参照）。

```sh
go install github.com/9renpoto/castd/cmd/castd@latest
```

またはクローンからビルドします。

```sh
git clone https://github.com/9renpoto/castd.git
cd castd
go build -o castd ./cmd/castd
```

マルチアーキテクチャ（`linux/amd64`、`linux/arm64`）の OCI イメージ `ghcr.io/9renpoto/castd` は [#11](https://github.com/9renpoto/castd/issues/11) で計画中です。

## 使い方

```sh
castd --version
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

### 予定している HTTP API

> [!NOTE]
> 未実装です（[#10](https://github.com/9renpoto/castd/issues/10)）。以下は Phase 1 の設計上の仕様です。

| メソッドとパス | 認証 | 目的 |
| --- | --- | --- |
| `GET /healthz` | なし | ヘルスチェック。 |
| `PUT /api/episodes/{id}` | Bearer | エピソードの作成、または冪等な置換（`multipart/form-data`）。 |
| `GET /api/episodes` | Bearer | エピソード一覧。 |
| `GET /api/episodes/{id}` | Bearer | エピソード 1 件の取得。 |
| `DELETE /api/episodes/{id}` | Bearer | エピソードの削除。 |

```sh
curl -X PUT "http://localhost:8080/api/episodes/ep-2026-12-15" \
  -H "Authorization: Bearer $CASTD_API_TOKEN" \
  -F "audio=@episode.mp3;type=audio/mpeg" \
  -F "title=Daily Briefing" \
  -F "description=Summary of today's notes." \
  -F "published_at=2026-12-15T05:00:00Z"
```

### フィードの配信

データディレクトリを読み取り専用で静的 Web サーバーにマウントし、ポッドキャストクライアント向けに HTTP Basic 認証と Byte-Range 対応を追加してください。`.castd/` が公開されないよう、ドットで始まるパスはすべて拒否します。参考の Nginx 設定は [#12](https://github.com/9renpoto/castd/issues/12) で計画中です。

## セキュリティ

- 管理 API は Bearer トークンを必要とします。`CASTD_ALLOW_UNAUTHENTICATED=true` を設定しない限り、トークンなしでは起動しません。
- `.castd/` には内部状態とステージングファイルが入ります。公開しないでください。
- 設計目標: 非 root ユーザーで、ルートファイルシステムを読み取り専用にし、データディレクトリだけを書き込み可能にして実行します。

## コントリビュート

Issue と Pull Request を歓迎します。

- ドキュメントと GitHub 上の文章は、[AGENTS.md](AGENTS.md) のとおり英語本文に、初期状態で閉じた `<details>` ブロックで対応する日本語訳を付けてください。
- テストファーストで開発してください。Pull Request を出す前に次を実行します。

  ```sh
  gofmt -s -l .
  go vet ./...
  go test -race ./...
  ```

- カバレッジバッジは CI の octocov が生成し、GitHub Pages の `https://9renpoto.github.io/castd/coverage.svg` に公開されます。リポジトリ設定で **Pages → Source** を **GitHub Actions** にしてください。

## ライセンス

[MIT](LICENSE) © 2026 9renpoto

</details>
