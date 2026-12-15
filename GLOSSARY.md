# castd Glossary

Core domain vocabulary for `castd`, a headless self-hosted private podcast feed daemon.

## Language

**Channel**:
A logical podcast publication stream that owns a set of episodes and renders a single RSS feed (Phase 1 uses the single `"default"` channel).
_Avoid_: Podcast, Show, Feed

**Episode**:
A single published audio entry identified by an Episode ID within a Channel, consisting of an MP3 media file and its metadata.
_Avoid_: Track, Clip, Audio item

**Episode ID**:
The caller-assigned URL-safe identifier (`{id}`) used as the stable `<guid isPermaLink="false">` and the MP3 filename stem (`episodes/{id}.mp3`).
_Avoid_: Slug, Key, Filename

**Feed**:
The generated RSS 2.0 XML document (`feed.xml`) containing channel metadata, privacy directives (`<itunes:block>yes</itunes:block>`, `<podcast:locked>yes</podcast:locked>`), and episode items.
_Avoid_: RSS, Playlist, Catalog

**Enclosure**:
The RSS `<enclosure>` reference pointing podcast clients to the episode's MP3 audio file URL (`{base_url}/episodes/{id}.mp3`) and exact byte length.
_Avoid_: Media file, Attachment

**Data Directory**:
The persistent directory (`CASTD_DATA_DIR`) shared between `castd` (read-write) and the static delivery server (read-only), containing `feed.xml`, `episodes/`, and `.castd/`.
_Avoid_: Storage root, Media folder

**State Index**:
The schema-versioned internal JSON file (`${CASTD_DATA_DIR}/.castd/state.json`) acting as the persistent source of truth for channel and episode metadata.
_Avoid_: Database, Metadata store, Catalog file

**Staging Area**:
The internal directory (`${CASTD_DATA_DIR}/.castd/tmp/`) on the same filesystem as the Data Directory where temporary files are written and `fsync`ed before atomic `rename(2)`.
_Avoid_: Scratch folder, Upload cache

<details>
<summary>日本語</summary>

# castd 用語集

ヘッドレスなセルフホスト型プライベートポッドキャスト配信デーモン `castd` のドメイン語彙定義。

## 用語

**Channel（チャンネル）**:
一連のエピソードを所有し 1 つの RSS フィードを生成する論理的な配信単位（Phase 1 では `"default"` の単一チャンネルのみを使用）。
_Avoid_: Podcast, Show, Feed

**Episode（エピソード）**:
Channel 内で Episode ID によって一意に識別される単一の音声エントリ。MP3 音声ファイルとメタデータで構成される。
_Avoid_: Track, Clip, Audio item

**Episode ID（エピソード ID）**:
呼び出し元が指定する URL セーフな識別子（`{id}`）。不変の `<guid isPermaLink="false">` および MP3 ファイル名（`episodes/{id}.mp3`）のベースとして使われる。
_Avoid_: Slug, Key, Filename

**Feed（フィード）**:
チャンネル情報、非公開制御タグ（`<itunes:block>yes</itunes:block>`・`<podcast:locked>yes</podcast:locked>`）、およびエピソード一覧を含む生成済み RSS 2.0 XML 文書（`feed.xml`）。
_Avoid_: RSS, Playlist, Catalog

**Enclosure（エンクロージャ）**:
ポッドキャストクライアントに対しエピソード MP3 の URL（`{base_url}/episodes/{id}.mp3`）と正確なバイト長を示す RSS `<enclosure>` 要素。
_Avoid_: Media file, Attachment

**Data Directory（データディレクトリ）**:
`castd`（読み書き）と静的配信サーバー（読み取り専用）で共有する永続ディレクトリ（`CASTD_DATA_DIR`）。`feed.xml`、`episodes/`、`.castd/` を格納する。
_Avoid_: Storage root, Media folder

**State Index（状態インデックス）**:
チャンネルおよびエピソードのメタデータの永続的ソース（Single Source of Truth）となる、スキーマバージョン付きの内部 JSON ファイル（`${CASTD_DATA_DIR}/.castd/state.json`）。
_Avoid_: Database, Metadata store, Catalog file

**Staging Area（ステージング領域）**:
Data Directory と同一ファイルシステム上に配置される内部作業ディレクトリ（`${CASTD_DATA_DIR}/.castd/tmp/`）。原子的な `rename(2)` の前に一時ファイル書き込みと `fsync` を行う。
_Avoid_: Scratch folder, Upload cache

</details>
