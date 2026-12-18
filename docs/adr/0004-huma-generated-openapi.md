# ADR 0004: Generate the Management API and OpenAPI Document with Huma

Status: proposed

## Context and Decision

The Phase 1 management API (`internal/api`) duplicated its routes, multipart fields, status codes, and response schemas in a hand-written `docs/openapi.yaml`. The two descriptions could drift without any test failing.

We decided to implement the management API with Huma v2 and generate the OpenAPI 3.1 document from the same operation definitions. `go generate ./internal/api` writes `public/openapi.yaml`, which is a build artifact and is not committed. CI regenerates it, validates it, and publishes it exactly as before.

## Considered Options

- **Hand-written specification with contract tests:** Keeps the dependency count at zero, but requires a YAML/OpenAPI test dependency and still leaves routes and validation metadata duplicated.
- **Annotation-based generation (`swag`):** Familiar, but annotations are another hand-maintained description, v2 has remained a release candidate, and OpenAPI 3.1 output is behind a flag.
- **Spec-first code generation (`oapi-codegen`):** Guarantees generated types, but the generated server runtime conflicts with the streaming multipart upload and custom error/connection handling, and it reverses the requested direction (code to document).
- **Huma v2:** Derives schemas, required fields, limits, security, and responses from typed handlers; the generated document is used directly and no separate metadata source remains.

## Consequences

- Huma v2 is compiled into the daemon and is the only third-party dependency. The stripped `linux/amd64` binary grows from about 7.53 MiB to 8.39 MiB (+0.82 MiB, +11.4%). It remains a single static `CGO_ENABLED=0` binary with no external runtime service.
- Huma's module requires Go 1.26 or newer, matching the module's Go 1.27 directive. Its module graph lists adapter and test dependencies, but `go list -deps ./cmd/castd` imports only the Huma core packages; none of the others are linked.
- Huma's automatic validation reports failures as 422. `huma.NewError` is replaced so validation is returned as 400 with the existing `{"error":{"code":"...","message":"..."}}` envelope and code names. A malformed MP3 remains 422 with `invalid_mp3`. Error response schemas are generated from the same custom error type.
- `huma.DefaultArrayNullable` is disabled and the default `$schema` link transformer is removed so response bodies keep their previous shape.
- Huma parses multipart forms with `multipart.ParseMultipartForm`, spooling files larger than 8 KiB to `os.TempDir()`. `cmd/castd` sets `TMPDIR` to `CASTD_DATA_DIR/.castd/tmp`, so the container can keep `readOnlyRootFilesystem: true` with only the data directory writable. The upload is then copied from the spool into the staging file, adding one extra write compared with the previous direct streaming path.
- The upload path still rejects unknown fields, preserves `Connection: close` for early errors, sets `Content-Length` through a small buffering writer, and keeps the atomic `fsync` + `rename` staging contract.
- The generated document is not tracked. CI always regenerates `public/openapi.yaml` from the current code, so it cannot drift from the handlers, but pull requests do not show its diff. Reviewers inspect the Huma operation definitions and the published documentation; local reviewers can run `go generate ./internal/api`.
- ADR 0001 is amended: "zero external dependencies" applies to runtime services and external binaries; the API layer now embeds one compile-time library, while MP3 processing remains pure Go.

<details>
<summary>日本語</summary>

# ADR 0004: Huma による管理 API と OpenAPI ドキュメントの生成

ステータス: proposed

## 背景と決定

Phase 1 の管理 API（`internal/api`）は、ルート、multipart フィールド、ステータスコード、レスポンススキーマを手書きの `docs/openapi.yaml` と二重に管理していた。両者が乖離してもテストは失敗しなかった。

そのため、管理 API を Huma v2 で実装し、同じオペレーション定義から OpenAPI 3.1 ドキュメントを生成する決定をした。`go generate ./internal/api` はビルド成果物である `public/openapi.yaml` を書き出し、これはコミットしない。CI は再生成して検証し、従来どおり公開する。

## 検討した選択肢

- **手書き仕様と契約テスト:** 依存ゼロは維持できるが、YAML/OpenAPI のテスト用依存が必要で、ルートと検証メタデータの二重管理も残る。
- **アノテーション生成（`swag`）:** 一般的だが、アノテーション自体がもう一つの手書き情報源であり、v2 はリリース候補のまま、OpenAPI 3.1 出力もフラグ依存である。
- **仕様先行のコード生成（`oapi-codegen`）:** 型の生成は保証されるが、生成サーバーのランタイムがストリーミング multipart アップロードや独自のエラー・接続処理と衝突し、「コードからドキュメント」という今回の方向とも逆になる。
- **Huma v2:** 型付きハンドラからスキーマ、必須フィールド、制限、セキュリティ、レスポンスを導出でき、生成ドキュメントをそのまま利用できるため、別のメタデータ源が不要になる。

## 影響・結果

- Huma v2 はデーモンに組み込まれ、唯一のサードパーティ依存になる。stripped な `linux/amd64` バイナリは約 7.53 MiB から 8.39 MiB へ増加する（+0.82 MiB、+11.4%）。外部ランタイムサービスを持たない `CGO_ENABLED=0` の静的単一バイナリのままである。
- Huma のモジュールは Go 1.26 以上を要求し、本モジュールの Go 1.27 指令と一致する。モジュールグラフにはアダプタやテスト用の依存が列挙されるが、`go list -deps ./cmd/castd` が取り込むのは Huma のコアパッケージのみで、それ以外はリンクされない。
- Huma の自動検証は失敗を 422 で返す。`huma.NewError` を置き換え、検証エラーを既存の `{"error":{"code":"...","message":"..."}}` エンベロープとコード名で 400 として返す。不正な MP3 は `invalid_mp3` の 422 のままとする。エラーレスポンスのスキーマも同じ独自型から生成する。
- `huma.DefaultArrayNullable` を無効化し、デフォルトの `$schema` リンクトランスフォーマーを外して、レスポンスボディの形を従来どおりに保つ。
- Huma は multipart フォームを `multipart.ParseMultipartForm` で解析し、8 KiB を超えるファイルを `os.TempDir()` に退避する。`cmd/castd` は `TMPDIR` を `CASTD_DATA_DIR/.castd/tmp` に設定するため、コンテナは `readOnlyRootFilesystem: true` かつデータディレクトリのみ書き込み可能なまま運用できる。アップロードは退避ファイルからステージングファイルへコピーされるため、従来の直接ストリーミングと比べて書き込みが 1 回増える。
- アップロード経路は未知フィールドの拒否、早期エラー時の `Connection: close`、小さなバッファリングライターによる `Content-Length`、`fsync` + `rename` による原子的ステージングの契約を維持する。
- 生成ドキュメントは追跡しない。CI は常に現在のコードから `public/openapi.yaml` を再生成するためハンドラとの乖離は起こらないが、Pull Request には差分が表示されない。レビューでは Huma のオペレーション定義と公開ドキュメントを確認し、ローカルでは `go generate ./internal/api` を実行する。
- ADR 0001 を改訂する。「外部依存ゼロ」は実行時サービスおよび外部バイナリに対するものとし、API 層はコンパイル時に組み込む 1 つのライブラリを許容する。MP3 解析は純粋 Go のままである。

</details>
