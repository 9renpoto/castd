# ADR 0004: Generate the OpenAPI Document from `swag` v2 Annotations

Status: proposed

## Context and Decision

The Phase 1 management API (`internal/api`) originally maintained its routes, multipart fields, status codes, and response schemas twice: once in Go handlers using the standard library (`net/http`), and once in a hand-written `docs/openapi.yaml`. Those two descriptions could drift without failing tests or CI.

We decided to annotate the existing standard-library API entrypoint (`cmd/castd/main.go`) and handlers/response structs (`internal/api/api.go`) with `swag` v2 doc comments and struct tags, and generate `public/openapi.yaml` (OpenAPI 3.1.0) via `go generate ./internal/api`. `cmd/openapi` pins `github.com/swaggo/swag/v2/cmd/swag@v2.0.0-rc6` and executes it with `go run`, post-processing known `v2.0.0-rc6` OpenAPI 3.1 gaps before writing `public/openapi.yaml`. `public/openapi.yaml` is a build artifact (already ignored under `public/`) and is not committed; CI regenerates it, validates it with Redocly CLI, and publishes the Pages artifact from it.

## Considered Options

- **Hand-written specification with contract tests:** Keeps runtime dependencies at zero, but requires a YAML/OpenAPI test dependency and leaves all route, field, and response metadata duplicated outside the Go code.
- **Huma v2 (`github.com/danielgtaylor/huma/v2`):** Derives OpenAPI 3.1 schemas, validation, and responses directly from typed handlers without comment drift, but introduces a third-party runtime dependency into `go.mod`, grows the stripped `linux/amd64` binary by ~11%, and spools multipart uploads via `TMPDIR` (`.castd/tmp`) rather than streaming directly into the staging file.
- **Spec-first code generation (`oapi-codegen`):** Reverses the desired code-to-spec direction and conflicts with the streaming multipart upload and custom error/connection handling.
- **`swag` v2 (`--v3.1`) via `go generate`:** Keeps `net/http` handlers and zero runtime dependencies intact while co-locating OpenAPI metadata directly on handlers and response types.

## Consequences

- `go.mod` remains dependency-free (`ADR 0001` is unchanged): zero third-party packages are linked into `castd`, the stripped `linux/amd64` binary size does not increase, `Dockerfile` stays unchanged, and multipart uploads continue streaming directly into staging files without `TMPDIR` spooling.
- OpenAPI annotations live in comments next to each handler and on exported response structs (`EpisodeResponse`, `ErrorEnvelope`, `ErrorBody`, `HealthResponse`). Unlike framework-driven generation (e.g. Huma), comments are still a second description that can drift from handler validation logic without compile-time enforcement.
- `github.com/swaggo/swag/v2` is currently a release candidate (`v2.0.0-rc6`). `cmd/openapi` runs deterministic post-processing (`postProcess`) with explicit anchor checks to compensate for `v2.0.0-rc6` gaps: removing the empty `externalDocs` block, adding `security: []` to `GET /healthz`, adding ECMA-262 `pattern` constraints to `{id}` path parameters and the `PUT` `link` field, and marking the `PUT` `requestBody` as `required: true`.
- Running `go generate ./internal/api` invokes `go run` on the pinned `swag` tool, which requires network access or a warm Go module cache.
- Because `public/openapi.yaml` is not tracked in Git, pull requests do not show spec YAML diffs; reviewers inspect the handler/struct annotations, `cmd/openapi`, and the published Redocly documentation.

<details>
<summary>日本語</summary>

# ADR 0004: `swag` v2 アノテーションからの OpenAPI ドキュメント生成

ステータス: proposed

## 背景と決定

Phase 1 の管理 API（`internal/api`）は、ルート、multipart フィールド、ステータスコード、レスポンススキーマを標準ライブラリ（`net/http`）の Go ハンドラと手書きの `docs/openapi.yaml` で二重管理しており、両者が乖離してもテストや CI で検知できなかった。

そのため、既存の標準ライブラリ実装（`cmd/castd/main.go` のエントリポイントおよび `internal/api/api.go` のハンドラ・レスポンス構造体）に `swag` v2 のドキュメントコメントと構造体タグを付与し、`go generate ./internal/api` から `public/openapi.yaml`（OpenAPI 3.1.0）を生成する決定をした。`cmd/openapi` が `github.com/swaggo/swag/v2/cmd/swag@v2.0.0-rc6` をピン留めして `go run` で実行し、`v2.0.0-rc6` の既知の OpenAPI 3.1 出力不足を後処理で補完して `public/openapi.yaml` を書き出す。`public/openapi.yaml` はビルド成果物（`public/` は既に ignore 対象）としてコミットせず、CI が毎回再生成して Redocly CLI で検証し、Pages アーティファクトを公開する。

## 検討した選択肢

- **手書き仕様と契約テスト:** 実行時依存ゼロは維持できるが、YAML/OpenAPI 検証用のテスト依存が必要になり、ルートやフィールド定義の二重管理も残る。
- **Huma v2（`github.com/danielgtaylor/huma/v2`）:** 型付きハンドラ定義から OpenAPI 3.1 スキーマやバリデーションを直接導出できコメント乖離を防げる一方、`go.mod` にサードパーティ実行時依存が加わり、stripped な `linux/amd64` バイナリが約 11% 増加し、multipart アップロードが `TMPDIR`（`.castd/tmp`）経由の一時退避になる。
- **仕様先行のコード生成（`oapi-codegen`）:** コードから仕様を生成したい向きと逆であり、ストリーミング multipart 処理や独自のエラー・接続制御と噛み合わない。
- **`go generate` 経由の `swag` v2（`--v3.1`）:** `net/http` ハンドラと実行時依存ゼロを維持したまま、OpenAPI メタデータをハンドラとレスポンス型に近接配置できる。

## 影響・結果

- `go.mod` の依存ゼロ（`ADR 0001`）を維持でき、サードパーティパッケージのリンク、stripped `linux/amd64` バイナリサイズの増加、`Dockerfile` の変更、および `TMPDIR` 退避による multipart の追加書き込みが発生しない。
- OpenAPI アノテーションは各ハンドラのコメントとエクスポートされたレスポンス構造体（`EpisodeResponse`、`ErrorEnvelope`、`ErrorBody`、`HealthResponse`）に置かれる。Huma のようなフレームワーク統合とは異なり、コメントとハンドラ実装の検証ロジック間の乖離はコンパイル時には検出されない。
- `github.com/swaggo/swag/v2` は現時点でリリース候補版（`v2.0.0-rc6`）である。`cmd/openapi` の `postProcess` は、空の `externalDocs` 削除、`GET /healthz` への `security: []` 付与、`{id}` パスパラメータと `PUT` の `link` フィールドへの `pattern` 付与、`PUT` の `requestBody` への `required: true` 付与をアンカー検査付きで決定的に補完する。
- `go generate ./internal/api` はピン留めされた `swag` CLI を `go run` で実行するため、ネットワークアクセスまたは Go モジュールキャッシュが必要になる。
- `public/openapi.yaml` を Git 追跡しないため、Pull Request の差分には仕様 YAML 自体は現れない。レビューではハンドラ・構造体のアノテーション、`cmd/openapi`、および公開される Redocly ドキュメントを確認する。

</details>
