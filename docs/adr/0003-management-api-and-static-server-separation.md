# ADR 0003: Management-API-Only Scope Separated from Read-Only Static Delivery Servers

Status: accepted

## Context and Decision

Private podcast clients such as Overcast rely on TLS, HTTP Basic authentication, and RFC 9110 Byte-Range (`Accept-Ranges: bytes`) responses when fetching `feed.xml` and MP3 enclosures, while producers need a small authenticated upload API.

We decided to scope `castd` strictly to the headless HTTP management API (`GET /healthz`, `/api/episodes*`) and atomic file generation (`feed.xml`, `episodes/{id}.mp3`), delegating public/subscriber static HTTP delivery, TLS termination, HTTP Basic authentication, Byte-Range streaming, and dotfile blocking to an external read-only web server such as Nginx or Caddy.

## Considered Options

- **Built-in static file serving and subscriber auth:** Lets a single container serve both API and RSS/MP3 traffic, but duplicates mature reverse-proxy responsibilities (Range requests, cache headers, TLS, Basic Auth) and widens the daemon's exposure.
- **Embedded management Web UI:** Adds frontend assets, session/CSRF concerns, and UI maintenance outside the headless pipeline-first goal.

## Consequences

- `castd` keeps a minimal codebase and narrow runtime attack surface focused on authenticated ingestion and atomic RSS generation.
- Production deployments pair `castd` with a read-only static server (documented in `examples/nginx/`) mounted against the shared data volume and configured to block `/.` paths.

<details>
<summary>日本語</summary>

# ADR 0003: 管理 API 専用スコープと読み取り専用静的配信サーバーとの責務分離

ステータス: accepted

## 背景と決定

Overcast をはじめとする標準ポッドキャストクライアントが `feed.xml` や MP3 を取得する際には、TLS・HTTP Basic 認証・RFC 9110 の Byte-Range（`Accept-Ranges: bytes`）配信が求められる一方、音声生成パイプライン側は軽量で認証付きのアップロード API を必要としている。

そのため、`castd` の責務をヘッドレスな HTTP 管理 API（`GET /healthz`、`/api/episodes*`）および原子的ファイル生成（`feed.xml`、`episodes/{id}.mp3`）に限定し、購読クライアント向けの静的 HTTP 配信・TLS 終端・HTTP Basic 認証・Byte-Range 配信・ドットファイル遮断は Nginx や Caddy 等の外部読み取り専用 Web サーバーに委譲する決定をした。

## 検討した選択肢

- **`castd` への静的配信・購読認証の組み込み:** 単一コンテナで完結できる一方、Byte-Range・キャッシュヘッダ・TLS・Basic 認証といった成熟したリバースプロキシの責務を重複実装することになり、攻撃面も広がる。
- **管理 Web UI の組み込み:** フロントエンド資産やセッション/CSRF 対策の保守が増え、API 主体の軽量デーモンという方針から外れる。

## 影響・結果

- `castd` は認証付き取り込みと原子的 RSS 生成に特化した最小コードベースと狭い攻撃面を維持できる。
- 運用時は共有データボリュームを読み取り専用でマウントし、`/.` パスを拒否する設定を備えた静的配信サーバー（`examples/nginx/` で例示）と併用する構成を前提とする。

</details>
