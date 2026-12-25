export const EPISODE_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;
export const MAX_TITLE_CHARS = 500;
export const MAX_DESCRIPTION_CHARS = 16384;
export const MAX_LINK_CHARS = 2048;

const MEDIA_TYPE_PATTERN =
  /^[a-z0-9][a-z0-9!#$&^_.+-]*\/[a-z0-9][a-z0-9!#$&^_.+-]*$/;

function hasControlChars(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code <= 0x1f || code === 0x7f) {
      return true;
    }
  }
  return false;
}

export interface AudioBinaryInput {
  data: Buffer | undefined;
  mimeType?: string;
  fileName?: string;
}

export interface ValidatedAudioBinary {
  data: Buffer;
  mimeType: string;
  fileName: string;
}

export function normalizeBaseUrl(raw: string): string {
  const trimmed = raw.trim();
  if (trimmed === "") {
    throw new Error("baseUrl must not be empty");
  }

  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error(
      `baseUrl must be a valid http:// or https:// URL: ${trimmed}`,
    );
  }

  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error("baseUrl must use http:// or https://");
  }
  if (parsed.host === "") {
    throw new Error("baseUrl must include a host");
  }
  if (parsed.search !== "" || trimmed.includes("?")) {
    throw new Error("baseUrl must not contain a query string");
  }
  if (parsed.hash !== "" || trimmed.includes("#")) {
    throw new Error("baseUrl must not contain a fragment");
  }

  let end = trimmed.length;
  while (end > 0 && trimmed[end - 1] === "/") {
    end -= 1;
  }
  return trimmed.slice(0, end);
}

export function validateEpisodeId(id: string): string {
  if (!EPISODE_ID_PATTERN.test(id) || id.includes("..")) {
    throw new Error(
      "episode id must match ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'",
    );
  }
  return id;
}

export function validateAudioBinary(
  input: AudioBinaryInput,
): ValidatedAudioBinary {
  if (!Buffer.isBuffer(input.data)) {
    throw new Error("audio binary data is required");
  }
  if (input.data.length === 0) {
    throw new Error("audio binary data must not be empty");
  }

  if (input.mimeType !== undefined && hasControlChars(input.mimeType)) {
    throw new Error("audio MIME type must not contain control characters");
  }

  const rawMime = (input.mimeType ?? "").trim();
  const baseMime = rawMime.split(";")[0]?.trim().toLowerCase() ?? "";
  if (rawMime !== "" && !MEDIA_TYPE_PATTERN.test(baseMime)) {
    throw new Error(`audio MIME type "${rawMime}" is not a valid MIME type`);
  }
  if (
    baseMime === "application/json" ||
    baseMime.endsWith("+json") ||
    baseMime.startsWith("text/")
  ) {
    throw new Error(
      `audio MIME type "${rawMime}" is not a valid audio payload`,
    );
  }

  const mimeType = baseMime || "audio/mpeg";
  const fileName = (input.fileName ?? "").trim() || "episode.mp3";

  return {
    data: input.data,
    mimeType,
    fileName,
  };
}
