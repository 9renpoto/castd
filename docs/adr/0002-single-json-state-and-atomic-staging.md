# ADR 0002: Single JSON State Index and Same-Filesystem Atomic Staging

Status: accepted

## Context and Decision

`castd` updates `episodes/{id}.mp3` and `feed.xml` while a separate read-only static web server (such as Nginx) serves the same data directory concurrently, and the container itself runs with `readOnlyRootFilesystem: true`.

We decided to persist episode metadata in a single schema-versioned JSON file (`${CASTD_DATA_DIR}/.castd/state.json` with `schema_version: 1` and `channels.default.episodes`) and stage all file writes inside `${CASTD_DATA_DIR}/.castd/tmp/` on the same filesystem so every target update completes via `fsync` followed by `rename(2)`, serialized by an in-process `sync.Mutex` and Unix `flock` on `.castd/lock`.

## Considered Options

- **SQLite (`castd.db`):** Provides transactional queries, but introduces WAL/SHM sidecar files and native C/CGO or third-party driver complexity for a workload that only upserts by `id` and sorts all episodes to render `feed.xml`.
- **Per-episode JSON files inside `episodes/`:** Avoids a single index file, but mixes private metadata into the public media directory and requires scanning all files and reconciling partial inconsistencies on every update.

## Consequences

- Zero C or SQLite dependencies, preserving pure Go static builds.
- Staging inside `.castd/tmp/` guarantees same-filesystem `rename(2)` atomicity and requires no writable `/tmp` under `readOnlyRootFilesystem: true`.
- A single dotfile rule (e.g., Nginx `location ~ /\. { deny all; }`) hides `.castd/state.json`, `.castd/tmp/`, and `.castd/lock` from public HTTP clients.
- `schema_version: 1` and `channels.default.episodes` plus `created_at`/`updated_at` timestamps accommodate future multi-channel and retention features without breaking the storage model.

<details>
<summary>日本語</summary>

# ADR 0002: 単一 JSON 状態インデックスと同一ファイルシステム上の原子的ステージング

ステータス: accepted

## 背景と決定

`castd` は読み取り専用の静的配信サーバー（Nginx 等）と同一データディレクトリを共有しながら `episodes/{id}.mp3` と `feed.xml` を更新する必要があり、またコンテナ自体は `readOnlyRootFilesystem: true` で動作させる要件がある。

そのため、エピソードメタデータはスキーマバージョン付きの単一 JSON ファイル（`${CASTD_DATA_DIR}/.castd/state.json`、`schema_version: 1`、`channels.default.episodes`）へ保存し、すべての書き込みを同一ファイルシステム上の `${CASTD_DATA_DIR}/.castd/tmp/` で一時作成・`fsync` したうえで `rename(2)` により原子置換し、プロセス内 `sync.Mutex` と `.castd/lock` 上の Unix `flock` で直列化する決定をした。

## 検討した選択肢

- **SQLite（`castd.db`）:** トランザクションや検索に強いが、`id` 単位の upsert と全件ソートによる `feed.xml` 生成のみの用途に対して WAL/SHM ファイル管理や C/CGO・外部ドライバ依存が過剰になる。
- **`episodes/` 配下の個別 JSON ファイル:** 単一インデックスファイルは不要になるが、公開ディレクトリに内部メタデータが混在し、更新のたびに全ファイル走査と不整合対策が必要になる。

## 影響・結果

- C や SQLite への依存がなくなり、純粋 Go による静的ビルドを維持できる。
- `.castd/tmp/` を同一マウント内に置くことで `rename(2)` の原子性が保証され、`readOnlyRootFilesystem: true` 下でも書き込み可能な `/tmp` を必要としない。
- Nginx 等で `location ~ /\. { deny all; }` の 1 ルールを設定するだけで `.castd/state.json`・`.castd/tmp/`・`.castd/lock` すべてを公開アクセスから遮断できる。
- `schema_version: 1`、`channels.default.episodes`、および `created_at`/`updated_at` により、将来のマルチチャンネル化やローテーション機能へ拡張しやすい構造を維持できる。

</details>
