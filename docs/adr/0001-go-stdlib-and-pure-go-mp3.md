# ADR 0001: Go Standard-Library-First Architecture and Pure-Go MP3 Analysis

Status: accepted (amended by ADR 0004, proposed)

## Context and Decision

`castd` must ship as a minimal, low-CVE, `non-root` multi-architecture (`linux/amd64`, `linux/arm64`) OCI container compatible with `readOnlyRootFilesystem: true`, while validating uploaded MP3 files and computing `<itunes:duration>` (integer seconds) without depending on external binaries such as `ffprobe`.

We decided to implement `castd` in Go using the standard library first (zero external runtime dependencies in Phase 1) and implement MP3 validation and duration calculation in pure Go (`internal/mp3`).

## Considered Options

- **Rust:** Offers strong memory safety and static binaries, but standard-library coverage for HTTP/multipart/XML is narrower and multi-arch CI build/cache complexity is higher.
- **Node.js / TypeScript:** Requires shipping a full runtime in the container image, increasing image size, memory footprint, and OS/runtime CVE surface.
- **Bundling `ffprobe`:** Maximizes tolerance for exotic media streams, but dramatically increases container image size, OS package maintenance, and subprocess execution attack surface.
- **Client-supplied duration:** Keeps the server simpler, but forces every upstream pipeline to inspect MP3 duration and weakens input validation.

## Consequences

- `CGO_ENABLED=0` produces a static single binary ideal for `gcr.io/distroless/static-debian12:nonroot`, keeping runtime CVE and supply-chain exposure minimal.
- `castd` owns MPEG 1/2/2.5 Layer III frame header parsing, ID3v2/ID3v1 skipping, and CBR/VBR (`Xing`/`Info`/`VBRI` plus full frame scan) duration tests in `internal/mp3`.

## Amendment (proposed by ADR 0004)

The zero-external-dependency constraint applies to runtime services and external binaries. The management API layer now compiles in Huma v2 so its OpenAPI 3.1 document is generated from the handlers (ADR 0004). MP3 analysis remains pure Go, the daemon still ships as a single `CGO_ENABLED=0` static binary, and no external runtime service is added.

<details>
<summary>日本語</summary>

# ADR 0001: Go 標準ライブラリ中心設計と純粋 Go による MP3 解析

ステータス: accepted（ADR 0004 により改訂予定）

## 背景と決定

`castd` は `readOnlyRootFilesystem: true` および `non-root` に対応した軽量・低 CVE なマルチアーキテクチャ（`linux/amd64` / `linux/arm64`）OCI コンテナとして配布しつつ、`ffprobe` 等の外部コマンドに依存せずにアップロードされた MP3 の妥当性検証と `<itunes:duration>`（整数秒）の計測を行う必要がある。

そのため、Phase 1 の実装言語として Go（標準ライブラリ中心・外部ランタイム依存ゼロ）を採用し、MP3 検証と再生時間計測を純粋 Go（`internal/mp3`）で実装する決定をした。

## 検討した選択肢

- **Rust:** 静的単一バイナリやメモリ安全性の利点がある一方、HTTP/multipart/XML の標準ライブラリ完結幅が Go より狭く、マルチアーキ CI のビルド・キャッシュ管理が重くなりやすい。
- **Node.js / TypeScript:** コンテナにランタイム一式を含める必要があり、イメージサイズ・常駐メモリ・ランタイム CVE 追従コストが増える。
- **`ffprobe` 同梱:** 変則的なストリームへの耐性は高いが、コンテナサイズの大幅増加と OS パッケージ/サブプロセス実行の攻撃面増大を招く。
- **クライアント指定の `duration`:** サーバー実装は単純になるが、呼び出し元パイプライン側に毎回再生時間計測を強いるうえ入力検証が弱くなる。

## 影響・結果

- `CGO_ENABLED=0` の静的単一バイナリにより `gcr.io/distroless/static-debian12:nonroot` 上で動作し、サプライチェーンおよび実行時 CVE の露出を最小限に抑えられる。
- `internal/mp3` における MPEG 1/2/2.5 Layer III フレームヘッダ解析、ID3v2/ID3v1 スキップ、CBR/VBR（`Xing`/`Info`/`VBRI` および全フレーム走査）の計測とテストを自前で保守する責務が生じる。

## 改訂（ADR 0004 による提案）

外部ランタイム依存ゼロの制約は、実行時サービスおよび外部バイナリに対するものとする。管理 API 層はハンドラから OpenAPI 3.1 ドキュメントを生成するため Huma v2 を組み込む（ADR 0004）。MP3 解析は純粋 Go のまま、デーモンは `CGO_ENABLED=0` の静的単一バイナリとして配布され、外部ランタイムサービスは追加されない。

</details>
