import assert from "node:assert/strict";
import { test } from "node:test";
import { buildEpisodeUpsertMultipart } from "./multipart";

test("buildEpisodeUpsertMultipart encodes required and optional fields with raw binary bytes", () => {
  const audioBytes = Buffer.from([0xff, 0xfb, 0x90, 0x00, 0x01, 0x02, 0x03]);
  const payload = buildEpisodeUpsertMultipart(
    {
      audio: {
        data: audioBytes,
        mimeType: "audio/mpeg",
        fileName: "daily.mp3",
      },
      title: "Daily Briefing 日本語",
      description: "Episode summary line 1\nline 2",
      publishedAt: "2026-12-15T05:00:00Z",
      link: "https://example.com/episodes/1",
      explicit: false,
    },
    "test-boundary-123",
  );

  assert.equal(
    payload.contentType,
    "multipart/form-data; boundary=test-boundary-123",
  );
  assert.equal(payload.contentLength, payload.body.length);

  const text = payload.body.toString("utf8");
  assert.match(text, /name="title"\r\n\r\nDaily Briefing 日本語\r\n/);
  assert.match(
    text,
    /name="description"\r\n\r\nEpisode summary line 1\nline 2\r\n/,
  );
  assert.match(text, /name="published_at"\r\n\r\n2026-12-15T05:00:00Z\r\n/);
  assert.match(
    text,
    /name="link"\r\n\r\nhttps:\/\/example\.com\/episodes\/1\r\n/,
  );
  assert.match(text, /name="explicit"\r\n\r\nfalse\r\n/);
  assert.match(
    text,
    /name="audio"; filename="daily\.mp3"\r\nContent-Type: audio\/mpeg\r\n\r\n/,
  );
  assert.ok(payload.body.includes(audioBytes));
  assert.ok(text.endsWith("--test-boundary-123--\r\n"));
});

test("buildEpisodeUpsertMultipart omits undefined or empty optional fields", () => {
  const payload = buildEpisodeUpsertMultipart(
    {
      audio: { data: Buffer.from([0x49, 0x44, 0x33]) },
      title: "Minimal",
      publishedAt: "   ",
      link: "",
    },
    "minimal-boundary",
  );

  const text = payload.body.toString("utf8");
  assert.match(text, /name="title"\r\n\r\nMinimal\r\n/);
  assert.doesNotMatch(text, /name="description"/);
  assert.doesNotMatch(text, /name="published_at"/);
  assert.doesNotMatch(text, /name="link"/);
  assert.doesNotMatch(text, /name="explicit"/);
});

test("buildEpisodeUpsertMultipart sanitizes filenames against header injection", () => {
  const payload = buildEpisodeUpsertMultipart(
    {
      audio: {
        data: Buffer.from([0x49, 0x44, 0x33]),
        fileName: 'weird"name\\\r\ninjected.mp3',
      },
      title: "Safe Filename",
    },
    "safe-boundary",
  );

  const text = payload.body.toString("utf8");
  assert.match(text, /name="audio"; filename="weird\\"name\\\\injected\.mp3"/);
});

test("buildEpisodeUpsertMultipart rejects invalid text lengths, audio, and boundaries", () => {
  const audio = { data: Buffer.from([0x49, 0x44, 0x33]) };

  assert.throws(
    () => buildEpisodeUpsertMultipart({ audio, title: "   " }),
    /title/i,
  );
  assert.throws(
    () => buildEpisodeUpsertMultipart({ audio, title: "あ".repeat(501) }),
    /title/i,
  );
  assert.throws(
    () =>
      buildEpisodeUpsertMultipart({
        audio,
        title: "ok",
        description: "あ".repeat(16385),
      }),
    /description/i,
  );
  assert.throws(
    () =>
      buildEpisodeUpsertMultipart({
        audio,
        title: "ok",
        link: `https://example.com/${"a".repeat(2048)}`,
      }),
    /link/i,
  );
  assert.throws(
    () =>
      buildEpisodeUpsertMultipart({
        audio: { data: Buffer.alloc(0) },
        title: "ok",
      }),
    /empty/i,
  );
  assert.throws(
    () =>
      buildEpisodeUpsertMultipart({ audio, title: "ok" }, "bad\r\nboundary"),
    /boundary/i,
  );
  assert.throws(
    () =>
      buildEpisodeUpsertMultipart({
        audio: {
          data: audio.data,
          mimeType: "audio/mpeg\r\nX-Injected: yes",
        },
        title: "ok",
      }),
    /mime/i,
  );
  assert.throws(
    () =>
      buildEpisodeUpsertMultipart({
        audio: {
          data: audio.data,
          mimeType: "not-a-mime",
        },
        title: "ok",
      }),
    /mime/i,
  );
});
