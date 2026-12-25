import assert from "node:assert/strict";
import { test } from "node:test";
import {
  normalizeBaseUrl,
  validateAudioBinary,
  validateEpisodeId,
} from "./validation";

test("normalizeBaseUrl trims trailing slashes and accepts http(s) URLs", () => {
  assert.equal(normalizeBaseUrl("http://castd:8080"), "http://castd:8080");
  assert.equal(
    normalizeBaseUrl("https://podcast.example.com/"),
    "https://podcast.example.com",
  );
  assert.equal(
    normalizeBaseUrl("https://podcast.example.com/prefix///"),
    "https://podcast.example.com/prefix",
  );
  assert.equal(
    normalizeBaseUrl("  https://podcast.example.com/  "),
    "https://podcast.example.com",
  );
  assert.equal(
    normalizeBaseUrl(`https://podcast.example.com/prefix${"/".repeat(10000)}`),
    "https://podcast.example.com/prefix",
  );
});

test("normalizeBaseUrl rejects invalid URLs, schemes, query strings, and fragments", () => {
  for (const raw of [
    "",
    "   ",
    "ftp://podcast.example.com",
    "file:///tmp/castd",
    "podcast.example.com",
    "https://podcast.example.com?foo=bar",
    "https://podcast.example.com#section",
    "https://podcast.example.com/prefix?foo=bar",
    "https://podcast.example.com/prefix#section",
  ]) {
    assert.throws(
      () => normalizeBaseUrl(raw),
      /baseUrl/i,
      `expected rejection for ${raw}`,
    );
  }
});

test("validateEpisodeId accepts valid Phase 1 IDs", () => {
  assert.equal(validateEpisodeId("ep-2026-12-15"), "ep-2026-12-15");
  assert.equal(validateEpisodeId("a"), "a");
  assert.equal(validateEpisodeId("A1._-z"), "A1._-z");
  const maxId = `a${"b".repeat(127)}`;
  assert.equal(validateEpisodeId(maxId), maxId);
});

test("validateEpisodeId rejects invalid IDs", () => {
  for (const id of [
    "",
    ".hidden",
    "-leading",
    "_leading",
    `a${"b".repeat(128)}`,
    "a..b",
    "ep..1",
    "dir/ep",
    "ep 1",
    "エピソード1",
  ]) {
    assert.throws(
      () => validateEpisodeId(id),
      /episode id/i,
      `expected rejection for ${id}`,
    );
  }
});

test("validateAudioBinary accepts non-empty binary buffers with audio or fallback metadata", () => {
  const data = Buffer.from([0x49, 0x44, 0x33, 0x04]);

  assert.deepEqual(
    validateAudioBinary({ data, mimeType: "audio/mpeg", fileName: "ep.mp3" }),
    {
      data,
      mimeType: "audio/mpeg",
      fileName: "ep.mp3",
    },
  );
  assert.deepEqual(
    validateAudioBinary({ data, mimeType: "application/octet-stream" }),
    {
      data,
      mimeType: "application/octet-stream",
      fileName: "episode.mp3",
    },
  );
  assert.deepEqual(validateAudioBinary({ data }), {
    data,
    mimeType: "audio/mpeg",
    fileName: "episode.mp3",
  });
  assert.deepEqual(
    validateAudioBinary({ data, mimeType: "AUDIO/MPEG; charset=binary" }),
    {
      data,
      mimeType: "audio/mpeg",
      fileName: "episode.mp3",
    },
  );
});

test("validateAudioBinary rejects missing, empty, JSON, and text payloads", () => {
  const nonEmpty = Buffer.from("not-audio");

  assert.throws(() => validateAudioBinary({ data: undefined }), /audio/i);
  assert.throws(() => validateAudioBinary({ data: Buffer.alloc(0) }), /empty/i);

  for (const mimeType of [
    "application/json",
    "application/json; charset=utf-8",
    "application/problem+json",
    "text/plain",
    "text/html; charset=utf-8",
    "TEXT/PLAIN",
  ]) {
    assert.throws(
      () => validateAudioBinary({ data: nonEmpty, mimeType }),
      /mime/i,
      `expected rejection for ${mimeType}`,
    );
  }
});

test("validateAudioBinary rejects control characters and malformed MIME types", () => {
  const nonEmpty = Buffer.from("not-audio");

  for (const mimeType of [
    "audio/mpeg\r\nX-Injected: yes",
    "audio/mpeg\n",
    "\r\n",
    "audio/mpeg; charset=utf-8\r\nX-Injected: 1",
    "audio/mpeg\u0000",
    "audio/mpeg bad",
    "not-a-mime",
    "; charset=utf-8",
    "/mpeg",
  ]) {
    assert.throws(
      () => validateAudioBinary({ data: nonEmpty, mimeType }),
      /mime/i,
      `expected rejection for ${JSON.stringify(mimeType)}`,
    );
  }
});
