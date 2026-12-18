# Reference Nginx deployment

This directory contains a minimal production-shaped deployment for `castd`:

- `castd` runs as `65532:65532` with a read-only root filesystem, `cap_drop:
  [ALL]`, and `no-new-privileges`.
- `nginx-unprivileged` serves `feed.xml` and `episodes/*.mp3` from the shared
  data volume, read-only.
- `feed.xml` and MP3 enclosures require HTTP Basic authentication.
- Byte-Range requests are answered with `206 Partial Content` (nginx's static
  module enables `Accept-Ranges: bytes` by default).
- Any path under `.castd/` is denied, so the state index and staging area are
  never exposed.

## Files

| File | Purpose |
| --- | --- |
| `compose.yaml` | `castd` plus the static Nginx server. |
| `nginx.conf` | Basic authentication, Byte-Range delivery, and `.castd/` blocking. |
| `.env.example` | Sample `CASTD_*` and port settings. |
| `htpasswd` | Basic authentication file (create locally, never commit). |
| `api_token` | Bearer token file for the management API (create locally, never commit). |

## Setup

1. Create the API token and the Basic authentication file:

   ```sh
   cd examples/nginx
   openssl rand -hex 32 > api_token
   sudo chgrp 65532 api_token
   chmod 640 api_token
   export BASIC_AUTH_PASSWORD='change-me'
   docker run --rm httpd:2.4-alpine htpasswd -nb listener "$BASIC_AUTH_PASSWORD" > htpasswd
   ```

   `castd` runs as `65532:65532`, so the token file must be readable by GID
   65532. `chgrp 65532` keeps it unreadable by other host users while allowing
   the daemon to read the file secret; the host user remains the owner and can
   read it for the `curl` examples. If you cannot set the group, `chmod 644`
   also works but makes the token readable by every local user.

2. Copy `.env.example` to `.env` and set `CASTD_PUBLIC_BASE_URL` to the public
   HTTPS URL that podcast clients use. The static server's public URL and the
   `CASTD_PUBLIC_BASE_URL` value must match, because enclosure URLs are built
   from it.

3. Start the stack:

   ```sh
   docker compose up -d
   ```

4. Upload an episode through the management API on `127.0.0.1:8080`:

   ```sh
   curl -X PUT "http://127.0.0.1:8080/api/episodes/ep-2026-12-15" \
     -H "Authorization: Bearer $(cat api_token)" \
     -F "audio=@episode.mp3;type=audio/mpeg" \
     -F "title=Daily Briefing"
   ```

5. Fetch the feed and the audio through Nginx on `127.0.0.1:8081`:

   ```sh
   curl -u "listener:${BASIC_AUTH_PASSWORD}" http://127.0.0.1:8081/feed.xml
   curl -u "listener:${BASIC_AUTH_PASSWORD}" -r 0-99 -D - -o /dev/null \
     http://127.0.0.1:8081/episodes/ep-2026-12-15.mp3
   ```

   The range response must be `206 Partial Content`, and a full response to the
   same URL must include `Accept-Ranges: bytes`.

6. Confirm that internal state is not reachable:

   ```sh
   curl -u "listener:${BASIC_AUTH_PASSWORD}" -o /dev/null -w '%{http_code}\n' \
     http://127.0.0.1:8081/.castd/state.json
   ```

   The response must be `403`.

## Production notes

- Terminate TLS in front of the static server. HTTP Basic credentials travel in
  clear text over plain HTTP, so do not publish port `8081` beyond localhost
  without TLS.
- Pin `CASTD_IMAGE` to an immutable digest (`ghcr.io/9renpoto/castd@sha256:...`)
  instead of `latest` for reproducible deployments.
- Add monitoring for `GET /healthz` on the management API.

<details>
<summary>日本語</summary>

# Nginx リファレンスデプロイ

このディレクトリには、`castd` の最小構成かつ本番想定のデプロイ例を置いています。

- `castd` は `65532:65532` で動作し、ルートファイルシステムは読み取り専用、
  `cap_drop: [ALL]`、`no-new-privileges` を指定しています。
- `nginx-unprivileged` が共有データボリュームから `feed.xml` と
  `episodes/*.mp3` を読み取り専用で配信します。
- `feed.xml` と MP3 エンクロージャには HTTP Basic 認証を要求します。
- Byte-Range リクエストには `206 Partial Content` を返します（nginx の static
  モジュールはデフォルトで `Accept-Ranges: bytes` を有効にしています）。
- `.castd/` 配下へのアクセスはすべて拒否し、状態インデックスやステージング
  領域を公開しません。

## ファイル

| ファイル | 用途 |
| --- | --- |
| `compose.yaml` | `castd` と静的配信 Nginx の構成。 |
| `nginx.conf` | Basic 認証、Byte-Range 配信、`.castd/` 遮断の設定。 |
| `.env.example` | `CASTD_*` とポート設定のサンプル。 |
| `htpasswd` | Basic 認証ファイル（ローカルで作成し、コミットしない）。 |
| `api_token` | 管理 API 用の Bearer トークンファイル（ローカルで作成し、コミットしない）。 |

## セットアップ

1. API トークンと Basic 認証ファイルを作成します:

   ```sh
   cd examples/nginx
   openssl rand -hex 32 > api_token
   sudo chgrp 65532 api_token
   chmod 640 api_token
   export BASIC_AUTH_PASSWORD='change-me'
   docker run --rm httpd:2.4-alpine htpasswd -nb listener "$BASIC_AUTH_PASSWORD" > htpasswd
   ```

   `castd` は `65532:65532` で動作するため、トークンファイルは GID 65532 から
   読める必要があります。`chgrp 65532` により他のホストユーザーからは読めない
   ままデーモンが file secret を読み取れます。ホストの実行ユーザーは所有者の
   ままなので、`curl` 用に読み取れます。グループを変更できない場合は
   `chmod 644` でも動作しますが、ローカルの全ユーザーがトークンを読めるように
   なります。

2. `.env.example` を `.env` にコピーし、`CASTD_PUBLIC_BASE_URL` をポッドキャスト
   クライアントが利用する公開 HTTPS URL に設定します。エンクロージャ URL は
   この値から生成されるため、静的配信サーバーの公開 URL と一致させる必要が
   あります。

3. スタックを起動します:

   ```sh
   docker compose up -d
   ```

4. `127.0.0.1:8080` の管理 API 経由でエピソードをアップロードします:

   ```sh
   curl -X PUT "http://127.0.0.1:8080/api/episodes/ep-2026-12-15" \
     -H "Authorization: Bearer $(cat api_token)" \
     -F "audio=@episode.mp3;type=audio/mpeg" \
     -F "title=Daily Briefing"
   ```

5. `127.0.0.1:8081` の Nginx 経由でフィードと音声を取得します:

   ```sh
   curl -u "listener:${BASIC_AUTH_PASSWORD}" http://127.0.0.1:8081/feed.xml
   curl -u "listener:${BASIC_AUTH_PASSWORD}" -r 0-99 -D - -o /dev/null \
     http://127.0.0.1:8081/episodes/ep-2026-12-15.mp3
   ```

   範囲指定した応答が `206 Partial Content` であること、および同じ URL への
   通常の応答に `Accept-Ranges: bytes` ヘッダーが含まれることを確認します。

6. 内部状態に到達できないことを確認します:

   ```sh
   curl -u "listener:${BASIC_AUTH_PASSWORD}" -o /dev/null -w '%{http_code}\n' \
     http://127.0.0.1:8081/.castd/state.json
   ```

   応答は `403` である必要があります。

## 本番運用の注意

- 静的配信サーバーの前段で TLS 終端を行ってください。Basic 認証の資格情報は
  平文 HTTP 上では平文で流れるため、TLS なしでポート `8081` を localhost 以外へ
  公開しないでください。
- 再現性のあるデプロイのため、`CASTD_IMAGE` は `latest` ではなく不変ダイジェスト
  （`ghcr.io/9renpoto/castd@sha256:...`）に固定してください。
- 管理 API の `GET /healthz` を監視対象に追加してください。

</details>
