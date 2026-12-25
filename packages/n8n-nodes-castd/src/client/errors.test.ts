import assert from "node:assert/strict";
import { test } from "node:test";
import { CastdApiError, parseCastdError } from "./errors";

test("parseCastdError extracts structured envelope from object and string bodies", () => {
  const fromResponseBody = parseCastdError({
    statusCode: 422,
    response: {
      statusCode: 422,
      body: {
        error: {
          code: "invalid_mp3",
          message: "uploaded audio is not a valid MP3 stream",
        },
      },
    },
  });

  assert.ok(fromResponseBody instanceof CastdApiError);
  assert.equal(fromResponseBody.statusCode, 422);
  assert.equal(fromResponseBody.code, "invalid_mp3");
  assert.equal(
    fromResponseBody.apiMessage,
    "uploaded audio is not a valid MP3 stream",
  );
  assert.match(fromResponseBody.message, /422/);
  assert.match(fromResponseBody.message, /invalid_mp3/);

  const fromCauseJsonString = parseCastdError({
    cause: {
      response: {
        status: 401,
        data: JSON.stringify({
          error: {
            code: "unauthorized",
            message: "missing or invalid bearer token",
          },
        }),
      },
    },
  });

  assert.equal(fromCauseJsonString.statusCode, 401);
  assert.equal(fromCauseJsonString.code, "unauthorized");
  assert.equal(
    fromCauseJsonString.apiMessage,
    "missing or invalid bearer token",
  );
});

test("parseCastdError handles plain-text HTTP errors and generic Errors", () => {
  const plainHttp = parseCastdError({
    response: {
      statusCode: 404,
      body: "404 page not found",
    },
  });

  assert.equal(plainHttp.statusCode, 404);
  assert.equal(plainHttp.code, undefined);
  assert.match(plainHttp.message, /404/);

  const generic = parseCastdError(new Error("socket hang up"));
  assert.equal(generic.statusCode, undefined);
  assert.equal(generic.code, undefined);
  assert.equal(generic.message, "socket hang up");

  const alreadyParsed = new CastdApiError("already parsed", {
    statusCode: 503,
    code: "storage_unavailable",
  });
  assert.equal(parseCastdError(alreadyParsed), alreadyParsed);
});
