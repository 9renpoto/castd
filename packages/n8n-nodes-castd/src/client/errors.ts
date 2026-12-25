export interface CastdApiErrorOptions {
  statusCode?: number;
  code?: string;
  apiMessage?: string;
  cause?: unknown;
}

export class CastdApiError extends Error {
  readonly statusCode?: number;
  readonly code?: string;
  readonly apiMessage?: string;

  constructor(message: string, options: CastdApiErrorOptions = {}) {
    super(
      message,
      options.cause !== undefined ? { cause: options.cause } : undefined,
    );
    this.name = "CastdApiError";
    this.statusCode = options.statusCode;
    this.code = options.code;
    this.apiMessage = options.apiMessage;
  }
}

interface ParsedEnvelope {
  code?: string;
  message?: string;
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  if (value !== null && typeof value === "object" && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  return undefined;
}

function asStatusCode(value: unknown): number | undefined {
  if (
    typeof value === "number" &&
    Number.isInteger(value) &&
    value >= 100 &&
    value <= 599
  ) {
    return value;
  }
  return undefined;
}

function parseEnvelope(raw: unknown): ParsedEnvelope | undefined {
  let candidate: unknown = raw;
  if (typeof candidate === "string") {
    const trimmed = candidate.trim();
    if (!trimmed.startsWith("{")) {
      return undefined;
    }
    try {
      candidate = JSON.parse(trimmed);
    } catch {
      return undefined;
    }
  }

  const root = asRecord(candidate);
  const errObj = asRecord(root?.error);
  if (!errObj) {
    return undefined;
  }

  const code =
    typeof errObj.code === "string" && errObj.code !== ""
      ? errObj.code
      : undefined;
  const message =
    typeof errObj.message === "string" && errObj.message !== ""
      ? errObj.message
      : undefined;
  if (code === undefined && message === undefined) {
    return undefined;
  }

  return { code, message };
}

function extractResponse(error: unknown): {
  statusCode?: number;
  body?: unknown;
} {
  const errObj = asRecord(error);
  if (!errObj) {
    return {};
  }

  const causeObj = asRecord(errObj.cause);
  const responseObj = asRecord(errObj.response) ?? asRecord(causeObj?.response);

  const statusCode =
    asStatusCode(errObj.httpCode) ??
    asStatusCode(errObj.statusCode) ??
    asStatusCode(errObj.status) ??
    asStatusCode(responseObj?.statusCode) ??
    asStatusCode(responseObj?.status) ??
    asStatusCode(causeObj?.statusCode) ??
    asStatusCode(causeObj?.status);

  const body =
    responseObj?.body ??
    responseObj?.data ??
    errObj.body ??
    errObj.data ??
    errObj.description;

  return { statusCode, body };
}

export function parseCastdError(error: unknown): CastdApiError {
  if (error instanceof CastdApiError) {
    return error;
  }

  const { statusCode, body } = extractResponse(error);
  const envelope = parseEnvelope(body);

  if (envelope) {
    const parts: string[] = ["castd API error"];
    if (statusCode !== undefined) {
      parts.push(`HTTP ${statusCode}`);
    }
    if (envelope.code !== undefined) {
      parts.push(`(${envelope.code})`);
    }
    const detail = envelope.message ? `: ${envelope.message}` : "";
    return new CastdApiError(`${parts.join(" ")}${detail}`, {
      statusCode,
      code: envelope.code,
      apiMessage: envelope.message,
      cause: error,
    });
  }

  const fallbackDetail =
    typeof body === "string" && body.trim() !== ""
      ? body.trim()
      : error instanceof Error && error.message !== ""
        ? error.message
        : String(error);

  if (statusCode !== undefined) {
    return new CastdApiError(
      `castd API error HTTP ${statusCode}: ${fallbackDetail}`,
      {
        statusCode,
        cause: error,
      },
    );
  }

  return new CastdApiError(fallbackDetail, { cause: error });
}
