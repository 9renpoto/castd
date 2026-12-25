import assert from "node:assert/strict";
import { test } from "node:test";
import { CastdApi } from "./CastdApi.credentials";

test("CastdApi defines metadata, properties, bearer auth, and /api/episodes test request", () => {
  const credential = new CastdApi();

  assert.equal(credential.name, "castdApi");
  assert.equal(credential.displayName, "castd API");
  assert.equal(
    credential.documentationUrl,
    "https://9renpoto.github.io/castd/",
  );

  const baseUrlProp = credential.properties.find(
    (prop) => prop.name === "baseUrl",
  );
  const apiTokenProp = credential.properties.find(
    (prop) => prop.name === "apiToken",
  );

  assert.ok(baseUrlProp);
  assert.equal(baseUrlProp.type, "string");
  assert.equal(baseUrlProp.required, true);

  assert.ok(apiTokenProp);
  assert.equal(apiTokenProp.type, "string");
  assert.equal(apiTokenProp.required, true);
  assert.equal(apiTokenProp.typeOptions?.password, true);

  assert.deepEqual(credential.authenticate, {
    type: "generic",
    properties: {
      headers: {
        Authorization: "=Bearer {{$credentials.apiToken}}",
      },
    },
  });

  assert.ok(credential.test);
  assert.ok("request" in credential.test);
  assert.equal(credential.test.request.method, "GET");
  assert.equal(credential.test.request.url, "/api/episodes");
  assert.equal(
    credential.test.request.baseURL,
    '={{$credentials.baseUrl.replace(/\\/+$/, "")}}',
  );
});
