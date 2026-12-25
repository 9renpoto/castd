import { randomBytes } from "node:crypto";
import {
  type AudioBinaryInput,
  MAX_DESCRIPTION_CHARS,
  MAX_LINK_CHARS,
  MAX_TITLE_CHARS,
  validateAudioBinary,
} from "./validation";

export interface EpisodeUpsertMultipartInput {
  audio: AudioBinaryInput;
  title: string;
  description?: string;
  publishedAt?: string;
  link?: string;
  explicit?: boolean;
}

export interface MultipartPayload {
  boundary: string;
  contentType: string;
  contentLength: number;
  body: Buffer;
}

const VALID_BOUNDARY_PATTERN = /^[A-Za-z0-9'()+_,-./:=?]{1,70}$/;

function countCodePoints(value: string): number {
  return [...value].length;
}

function sanitizeFileName(fileName: string): string {
  return fileName
    .replace(/[\r\n]/g, "")
    .replace(/\\/g, "\\\\")
    .replace(/"/g, '\\"');
}

function appendTextField(
  parts: Buffer[],
  boundary: string,
  name: string,
  value: string,
): void {
  parts.push(
    Buffer.from(
      `--${boundary}\r\nContent-Disposition: form-data; name="${name}"\r\n\r\n${value}\r\n`,
      "utf8",
    ),
  );
}

export function buildEpisodeUpsertMultipart(
  input: EpisodeUpsertMultipartInput,
  boundary?: string,
): MultipartPayload {
  const resolvedBoundary =
    boundary ?? `castd-${randomBytes(16).toString("hex")}`;
  if (!VALID_BOUNDARY_PATTERN.test(resolvedBoundary)) {
    throw new Error(
      "multipart boundary contains invalid characters or exceeds 70 bytes",
    );
  }

  const audio = validateAudioBinary(input.audio);

  const title = input.title.trim();
  if (title === "" || countCodePoints(title) > MAX_TITLE_CHARS) {
    throw new Error(
      `title must be non-empty and at most ${MAX_TITLE_CHARS} characters`,
    );
  }

  if (
    input.description !== undefined &&
    countCodePoints(input.description) > MAX_DESCRIPTION_CHARS
  ) {
    throw new Error(
      `description must be at most ${MAX_DESCRIPTION_CHARS} characters`,
    );
  }

  const trimmedLink = input.link?.trim();
  if (
    trimmedLink !== undefined &&
    trimmedLink !== "" &&
    countCodePoints(trimmedLink) > MAX_LINK_CHARS
  ) {
    throw new Error(`link must be at most ${MAX_LINK_CHARS} characters`);
  }

  const parts: Buffer[] = [];
  appendTextField(parts, resolvedBoundary, "title", title);

  if (input.description !== undefined) {
    appendTextField(parts, resolvedBoundary, "description", input.description);
  }

  const trimmedPublishedAt = input.publishedAt?.trim();
  if (trimmedPublishedAt !== undefined && trimmedPublishedAt !== "") {
    appendTextField(
      parts,
      resolvedBoundary,
      "published_at",
      trimmedPublishedAt,
    );
  }

  if (trimmedLink !== undefined && trimmedLink !== "") {
    appendTextField(parts, resolvedBoundary, "link", trimmedLink);
  }

  if (input.explicit !== undefined) {
    appendTextField(
      parts,
      resolvedBoundary,
      "explicit",
      input.explicit ? "true" : "false",
    );
  }

  const safeFileName = sanitizeFileName(audio.fileName);
  parts.push(
    Buffer.from(
      `--${resolvedBoundary}\r\n` +
        `Content-Disposition: form-data; name="audio"; filename="${safeFileName}"\r\n` +
        `Content-Type: ${audio.mimeType}\r\n\r\n`,
      "utf8",
    ),
  );
  parts.push(audio.data);
  parts.push(Buffer.from(`\r\n--${resolvedBoundary}--\r\n`, "utf8"));

  const body = Buffer.concat(parts);
  return {
    boundary: resolvedBoundary,
    contentType: `multipart/form-data; boundary=${resolvedBoundary}`,
    contentLength: body.length,
    body,
  };
}
