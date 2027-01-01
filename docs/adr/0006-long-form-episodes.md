# ADR 0006: Publish long-form episodes and rotate episode files

Status: proposed

## Context

[Issue #56](https://github.com/9renpoto/castd/issues/56) targets daily 30-minute MP3s. At 22 MB each, 30 episodes occupy about 660 MB before sidecars. The current 256 MiB default limits one audio upload, not accumulated storage. All new fields and limits below are proposals.

[The API](../../internal/api/api.go) streams multipart uploads and rejects unknown fields. [Storage](../../internal/storage/storage.go) replaces MP3, state and feed in that order. Delete updates state and feed before removing audio. [RSS](../../internal/rss/rss.go) already declares the podcast namespace and emits plain descriptions. The Nginx example allows only the feed and MP3s.

## Proposed upload contract

Keep authenticated `PUT /api/episodes/{id}`, required `audio` and `title`, existing metadata rules, 201 on create and 200 on replacement. Accept these optional parts once in any order. Validate the complete request before publication. Decode UTF-8 strictly and reject NUL and XML-invalid characters.

- `show_notes_html` (128 KiB text). Under ADR 0001, start with a well-formed XHTML fragment parsed with strict Go XML tokens. Rebuild only text, `p`, `br`, `em`, `strong` and `a` with an absolute HTTPS `href`. Reject namespaces, directives, other attributes, credentials and unsafe schemes after entity decoding. Render timestamps as labels such as 03:15. Use chapters for seeking.
- `chapters` (256 KiB, `application/json+chapters`). Accept a [JSON Chapters](https://podcasting2.org/docs/podcast-namespace/examples/chapters/jsonChapters) subset with `version` "1.2.0" and 1–500 entries in `chapters`. Require a nonblank `title` and finite numeric `startTime` in seconds, strictly increasing from zero and below measured duration. Reject duplicate keys, unsupported fields and trailing data.
- `transcript` (2 MiB, `text/vtt`). Start with one [WebVTT](https://www.w3.org/TR/webvtt1/) file, a WEBVTT header, blank line and 1–10,000 plain cues. Require valid timestamps, nondecreasing starts and start < end ≤ measured duration plus one second for rounding. Reject markup, styles and settings. Optional `transcript_language` accepts a two-letter language with optional two-letter region (e.g. ja, en-US) only with a transcript. Omission inherits the channel language.

Keep the audio limit. Extend the current total body cap of audio limit + 1 MiB by the three part budgets above. Bound reads before allocation, including chunked requests. Keep 400 for malformed, empty, duplicate or unknown fields, 413 for new part or body overflow, 415 for unsupported media types and 422 for invalid MP3. Return the existing error envelope with the failing field, never its contents.

Treat PUT as full replacement of the new fields. Omission clears old notes and sidecars so new audio cannot inherit stale timings. Warn users that legacy writers can clear rich data and upgrade them before enabling it. Keep old response fields and add only optional notes, sidecar URLs and language to Upsert, Get and List. Never inline sidecar bodies.

## Feed and static delivery

Preserve GUID, enclosure and XML-escaped plain `description`. Only when notes exist, declare `xmlns:content="http://purl.org/rss/1.0/modules/content/"` and wrap rebuilt HTML in `content:encoded` CDATA. Split any `]]>` across CDATA sections. Encode HTML text and attributes once before wrapping. Never interpolate raw input into XML.

For each published sidecar emit one item element with XML-escaped absolute `url` built from the configured public base and escaped ID, and matching `type`. Map [podcast:chapters](https://podcasting2.org/docs/podcast-namespace/tags/chapters) to `episodes/{id}.chapters.json` and [podcast:transcript](https://podcasting2.org/docs/podcast-namespace/tags/transcript) to `episodes/{id}.vtt`, adding `language` when supplied. Under ADR 0003 extend the static allowlist only for these paths with the part MIME types above, subscriber auth, revalidation and dotfile denial.

## Publication and recovery

1. Follow ADR 0002. Stream into private `.castd/tmp/` on the same filesystem. Under the mutex and flock, reload state, plan rotation and stage the complete next state and feed. Read schema 1 with absent metadata. Before first use, back up state and migrate to schema 2 with notes, language, sidecar sizes, a commit ID and pending cleanup records. Require old binaries to reject v2 to prevent silent metadata loss. Downgrades require restoring matching files and state.
2. Persist backups and a private recovery journal before replacing files. Sync staged files, rename media first, then state (commit point), then feed. Sync affected directories after each rename. Before commit restore backups and remove only new files from this attempt. After commit regenerate the feed from state before cleanup. On ambiguous failure retain the journal, report an error and block mutations until locked recovery succeeds on restart or retry.
3. Atomic rename protects each file. A cached feed can still see a different generation at stable URLs. Immutable generation URLs improve consistency but change the requested paths and need garbage collection.

## Rotation policy

Default both proposed settings `CASTD_MAX_EPISODES` and `CASTD_MAX_EPISODE_BYTES` to zero (disabled). Reject negatives and overflow. Start with a dry-run report of candidate IDs and bytes before opting in. On PUT count the replacement once and sum live MP3, chapter and VTT bytes. Protect the incoming ID. Remove other episodes from the plan oldest `published_at` first, then ID ascending, until both enabled limits hold. If the incoming episode alone exceeds the budget, return 413 without eviction.

Use one cleanup path for DELETE, omitted sidecars and rotation. Only after durable feed publication, recheck pending records under lock against live references and recorded file identity. Unlink only owned regular files beneath the trusted episodes directory using validated IDs and fixed suffixes. Never glob, follow symlinks or trust uploaded paths. Cancel stale work on ID reuse. Treat missing files as cleaned, report other failures and retry without pruning extra episodes.

This is a live media budget. Reserve separate disk headroom for staging, backups, state, feed and pending deletions. On insufficient space fail the write before eviction. Never delete first to make room.

## Rollout and acceptance tests

- After agreement, update handler annotations and verify generated OpenAPI via `go generate ./internal/api` and Redocly (ADR 0004). Deploy static rules and server before the [community node](../../packages/n8n-nodes-castd/README.md) (ADR 0005). Add optional Episode Upsert controls for HTML text, chapter JSON, VTT binary property and language. Omit unset parts, preserve credentials and audio handling, and surface old-server `unknown_field` errors without silently retrying with data removed.
- Test legacy PUT and v1 fixtures, both sides of every limit, chunked and reordered parts, malicious links, invalid times and UTF-8. Parse RSS back to check namespaces, omission, query ampersands and CDATA boundaries. Exercise n8n Upsert → Get/List → authenticated static fetch → Delete with a real daemon and static server. Check MIME, dotfile denial and unchanged MP3 Range delivery.
- Inject disk-full, sync, rename and unlink failures around each commit step. Restart twice to prove recovery is repeatable. Race PUT and DELETE, test equal dates, disabled and combined limits, ID reuse, symlinks and unrelated files. Verify no current reference loses its target.

## Questions before implementation

1. Can producers emit restricted XHTML and plain WebVTT, or do we need a reviewed HTML sanitizer, JSON transcripts or multiple languages? Confirm the limits against real 30-minute samples.
2. Should older writers explicitly opt in to clearing rich fields? Is the recovery cost of schema 2 justified, and are stable URLs acceptable during replacement?
3. Should rotation use creation time for backfills or defer deletion for cached feeds? Agree on the dry-run interface and disk reserve before enabling automatic deletion.

<details>
<summary>日本語</summary>

# ADR 0006: 長尺エピソードの公開とファイルのローテーション

状態: 提案中

## 背景

[Issue #56](https://github.com/9renpoto/castd/issues/56) は毎日約30分の MP3 配信を想定する。1本22 MB なら30本で付随ファイルを含めず約660 MB になる。現在の既定値256 MiB は音声1件の上限で、蓄積容量は制限しない。以下の新規項目と上限はすべて提案段階にある。

[API](../../internal/api/api.go) は multipart をストリーム処理し、未知の項目を拒否する。[ストレージ](../../internal/storage/storage.go) は MP3、状態、フィードの順に置換する。削除時は状態とフィードを更新してから音声を消す。[RSS](../../internal/rss/rss.go) は podcast 名前空間を宣言済みで、説明文は平文で出力する。Nginx の例で配信できるのはフィードと MP3 のみ。

## アップロード契約案

認証付き `PUT /api/episodes/{id}`、必須の `audio` と `title`、既存メタデータの規則、新規201・置換200を維持する。以下の任意パートは各1回、順不同とし、リクエスト全体を検証してから公開する。UTF-8 を厳密に検証し、NUL と XML で無効な文字を拒否する。

- `show_notes_html`（テキスト128 KiB）。ADR 0001 に従い、まず整形式の XHTML 断片を Go の厳格な XML トークン解析で読む。テキスト、`p`、`br`、`em`、`strong` と絶対 HTTPS の `href` を持つ `a` だけを再構築する。名前空間、処理指令、他の属性、実体参照展開後の認証情報や危険なスキームを拒否する。時刻は 03:15 のようなラベルとし、頭出しはチャプターで行う。
- `chapters`（256 KiB、`application/json+chapters`）。[JSON Chapters](https://podcasting2.org/docs/podcast-namespace/examples/chapters/jsonChapters) のうち `version` が "1.2.0"、`chapters` が1〜500件の形式を受け付ける。空白だけでない `title` と有限の数値秒 `startTime` を必須とし、0から厳密に増加して実測尺未満とする。重複キー、未対応項目、末尾の余分なデータは拒否する。
- `transcript`（2 MiB、`text/vtt`）。まず [WebVTT](https://www.w3.org/TR/webvtt1/) 1件に限定し、WEBVTT ヘッダー、空行、平文キュー1〜10,000件を要求する。時刻形式を検証し、開始は非減少、開始 < 終了 ≤ 実測尺＋丸め許容1秒とする。マークアップ、スタイル、設定は拒否する。任意の `transcript_language` は字幕と同時に限り、言語2文字と任意の地域2文字（例 ja、en-US）を受け付ける。省略時はチャンネル言語を継承する。

音声上限を維持し、現行の本文上限（音声上限＋1 MiB）に上記3項目の容量枠を加える。チャンク転送を含め、メモリ確保前に読み取り量を制限する。新項目の不正値・空値、重複・未知項目は400、新パートや本文の超過は413、未対応の媒体型は415、不正な MP3 は422とする。既存のエラー形式で項目名を示し、内容は返さない。

新項目は PUT で全置換する。省略時は以前のノートと付随ファイルを解除し、新音声に古い時刻を引き継がせない。旧クライアントで上書きすると新項目が消えることを告知し、利用開始前に更新する。Upsert、Get、List は既存の応答項目を保ち、任意のノート、付随ファイル URL、言語のみ追加する。付随ファイル本体は含めない。

## フィードと静的配信

GUID、enclosure、XML エスケープした平文の `description` を維持する。ノートがある場合のみ `xmlns:content="http://purl.org/rss/1.0/modules/content/"` を宣言し、再構築した HTML を `content:encoded` の CDATA に入れる。`]]>` は CDATA 区間を分割する。HTML のテキストと属性は格納前に一度だけエスケープし、生入力を XML に直接埋め込まない。

公開済み付随ファイルごとに item 内に要素を1つ出力し、設定した公開ベースとパス用にエスケープした ID から絶対 `url` を作り、XML 属性としてエスケープして対応する `type` を添える。[podcast:chapters](https://podcasting2.org/docs/podcast-namespace/tags/chapters) は `episodes/{id}.chapters.json`、[podcast:transcript](https://podcasting2.org/docs/podcast-namespace/tags/transcript) は `episodes/{id}.vtt` に対応し、指定時は `language` も付ける。ADR 0003 に従い静的配信の許可対象はこの2経路だけ追加し、上記 MIME 型、購読者認証、キャッシュ再検証、隠しファイル拒否を適用する。

## 公開と復旧

1. ADR 0002 に従い、同一ファイルシステムの非公開 `.castd/tmp/` にストリーム保存する。mutex と flock の下で状態を再読込し、ローテーションを計画して次の状態とフィードを準備する。スキーマ1は新項目なしとして読む。初回利用前に状態をバックアップし、ノート、言語、付随ファイルサイズ、コミット ID、削除待ち記録を持つスキーマ2へ移行する。旧バイナリが v2 を拒否することを確認し、意図しない情報消失を防ぐ。戻す場合は対応するファイルと状態を一緒に復元する。
2. 置換前にバックアップと非公開の復旧記録を永続化する。準備ファイルを同期し、メディア、状態（コミット点）、フィードの順にリネームして都度関連ディレクトリを同期する。コミット前はバックアップを戻し、今回新規作成したファイルだけを除く。コミット後は状態からフィードを再生成してから削除する。結果が不明なら記録を残してエラーを返し、再起動または再試行時にロック下の復旧が成功するまで更新を止める。
3. 原子的なリネームが保護するのは各ファイル単位である。固定 URL では古いフィードから別世代のファイルが見える場合がある。世代別の不変 URL なら整合性は上がるが、要求された経路の変更と不要世代の回収が必要になる。

## ローテーション方針

提案する `CASTD_MAX_EPISODES` と `CASTD_MAX_EPISODE_BYTES` は既定値0（無効）とし、負数と桁あふれを拒否する。有効化前に削除候補 ID と容量を試算する。PUT 時は置換分を1件として、公開対象の MP3、チャプター、VTT のバイト数を合計する。今回の ID は保護し、有効な上限を両方満たすまで他の回を `published_at` の古い順、同時刻は ID 昇順で計画から外す。今回の1件だけで超過するなら削除せず413を返す。

DELETE、省略した付随ファイル、ローテーションは同じ削除処理を使う。フィードの永続化後に限り、ロック下で削除待ち記録を現行の参照と記録したファイル識別情報に照らして再確認する。検証済み ID と固定の拡張子を使い、信頼できる episodes 配下の管理対象の通常ファイルだけを削除する。一括パターン、シンボリックリンク追跡、入力されたパスは使わない。ID 再利用時は古い削除予定を取り消す。既にない場合は完了扱いとし、他の失敗は報告して追加削除せず再試行する。

上限は公開対象メディアに適用する。準備領域、バックアップ、状態、フィード、削除待ち用の空き容量は別に確保する。空き不足なら先に既存回を消して場所を作らず、書き込みを失敗させる。

## 導入順序と受け入れテスト

- 合意後、ハンドラー注釈を更新し、`go generate ./internal/api` と Redocly で生成 OpenAPI を検証する（ADR 0004）。静的配信設定とサーバーを先に導入し、[コミュニティノード](../../packages/n8n-nodes-castd/README.md)（ADR 0005）の Episode Upsert に HTML テキスト、章 JSON、VTT バイナリプロパティ、言語を任意追加する。未設定パートは送らず、認証と音声処理を維持し、旧サーバーの `unknown_field` はデータを落として自動再送せず利用者に示す。
- 従来の PUT と v1 データ、各上限の前後、チャンク転送、順序変更、悪意あるリンク、不正な時刻と UTF-8 を試験する。RSS を再解析して名前空間、省略、クエリの & と CDATA 境界を確認する。実デーモンと静的サーバーで n8n Upsert → Get/List → 認証付き静的取得 → Delete を通し、MIME、隠しファイル拒否、既存 MP3 の Range 配信を確認する。
- 各コミット段階で容量不足、同期・リネーム・削除失敗を注入し、2回再起動して復旧の反復安全性を確認する。PUT と DELETE の競合、同日時、上限無効・併用、ID 再利用、シンボリックリンク、無関係なファイルを試験し、現行の参照先が失われないことを確認する。

## 実装前の論点

1. 生成側は制限付き XHTML と平文 WebVTT を送れるか。審査済み HTML サニタイザー、JSON 字幕、多言語対応が必要か。30分の実データで上限を確認したい。
2. 旧クライアントによる新項目の解除には明示指定を要求するか。スキーマ2の復旧コストは妥当か。置換時の固定 URL の制約を許容できるか。
3. 過去回の追加を考慮して作成日時順にするか。キャッシュ済みフィード向けに削除を遅らせるか。自動削除の有効化前に試算方法と必要な空き容量を決めたい。

</details>
