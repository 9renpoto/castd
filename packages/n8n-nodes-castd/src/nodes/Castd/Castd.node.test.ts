import assert from "node:assert/strict";
import { test } from "node:test";
import {
  type IBinaryData,
  type IDataObject,
  type IExecuteFunctions,
  type IHttpRequestOptions,
  type INode,
  type INodeExecutionData,
  NodeApiError,
  NodeOperationError,
} from "n8n-workflow";
import { Castd } from "./Castd.node";

interface RecordedAuthCall {
  credentialsType: string;
  options: IHttpRequestOptions;
}

interface MockItemConfig {
  json?: IDataObject;
  binary?: Record<string, IBinaryData>;
  binaryBuffers?: Record<string, Buffer>;
  params?: Record<string, unknown>;
}

interface MockExecuteConfig {
  items: MockItemConfig[];
  baseUrl?: string;
  continueOnFail?: boolean;
  onAuthRequest?: (
    credentialsType: string,
    options: IHttpRequestOptions,
    callIndex: number,
  ) => Promise<unknown> | unknown;
  onHttpRequest?: (
    options: IHttpRequestOptions,
    callIndex: number,
  ) => Promise<unknown> | unknown;
}

const TEST_NODE: INode = {
  id: "castd-node-1",
  name: "castd",
  type: "n8n-nodes-castd.castd",
  typeVersion: 1,
  position: [0, 0],
  parameters: {},
};

function createMockExecuteFunctions(config: MockExecuteConfig): {
  ctx: IExecuteFunctions;
  authCalls: RecordedAuthCall[];
  httpCalls: IHttpRequestOptions[];
} {
  const authCalls: RecordedAuthCall[] = [];
  const httpCalls: IHttpRequestOptions[] = [];

  const executionItems: INodeExecutionData[] = config.items.map((item) => ({
    json: item.json ?? {},
    ...(item.binary ? { binary: item.binary } : {}),
  }));

  const ctx = {
    getInputData: () => executionItems,
    getCredentials: async (name: string) => {
      assert.equal(name, "castdApi");
      return {
        baseUrl: config.baseUrl ?? "http://castd:8080/",
        apiToken: "test-token",
      };
    },
    getNode: () => TEST_NODE,
    continueOnFail: () => config.continueOnFail ?? false,
    getNodeParameter: (
      parameterName: string,
      itemIndex: number,
      fallbackValue?: unknown,
    ) => {
      const params = config.items[itemIndex]?.params ?? {};
      if (parameterName in params) {
        return params[parameterName];
      }
      return fallbackValue;
    },
    helpers: {
      assertBinaryData: (itemIndex: number, propertyName: string) => {
        const binary = config.items[itemIndex]?.binary?.[propertyName];
        if (!binary) {
          throw new NodeOperationError(
            TEST_NODE,
            `No binary data property "${propertyName}" does not exist on item`,
            { itemIndex },
          );
        }
        return binary;
      },
      getBinaryDataBuffer: async (itemIndex: number, propertyName: string) => {
        const buf = config.items[itemIndex]?.binaryBuffers?.[propertyName];
        if (!buf) {
          throw new NodeOperationError(
            TEST_NODE,
            `Binary buffer missing for property "${propertyName}"`,
            { itemIndex },
          );
        }
        return buf;
      },
      httpRequestWithAuthentication: async (
        credentialsType: string,
        options: IHttpRequestOptions,
      ) => {
        const callIndex = authCalls.length;
        authCalls.push({ credentialsType, options });
        if (config.onAuthRequest) {
          return await config.onAuthRequest(
            credentialsType,
            options,
            callIndex,
          );
        }
        return undefined;
      },
      httpRequest: async (options: IHttpRequestOptions) => {
        const callIndex = httpCalls.length;
        httpCalls.push(options);
        if (config.onHttpRequest) {
          return await config.onHttpRequest(options, callIndex);
        }
        return undefined;
      },
    },
  } as unknown as IExecuteFunctions;

  return { ctx, authCalls, httpCalls };
}

function makeEpisode(id: string): IDataObject {
  return {
    id,
    title: `Episode ${id}`,
    description: "",
    published_at: "2026-12-15T05:00:00Z",
    duration_seconds: 120,
    size_bytes: 2048,
    enclosure_url: `https://podcast.example.com/episodes/${id}.mp3`,
    created_at: "2026-12-15T05:00:00Z",
    updated_at: "2026-12-15T05:00:00Z",
  };
}

test("Castd node exposes expected metadata, credentials, resources, and operations", () => {
  const node = new Castd();
  const { description } = node;

  assert.equal(description.name, "castd");
  assert.equal(description.displayName, "castd");
  assert.equal(description.icon, "fa:podcast");
  assert.deepEqual(description.credentials, [
    { name: "castdApi", required: true },
  ]);

  const resourceProp = description.properties.find(
    (p) => p.name === "resource",
  );
  assert.ok(resourceProp && "options" in resourceProp);
  const resources = (resourceProp.options as Array<{ value: string }>).map(
    (o) => o.value,
  );
  assert.deepEqual(resources, ["episode", "system"]);

  const opValues = description.properties
    .filter((p) => p.name === "operation" && "options" in p)
    .flatMap((p) =>
      (p.options as Array<{ value: string }>).map((o) => o.value),
    );
  assert.deepEqual(opValues.sort(), [
    "delete",
    "get",
    "healthCheck",
    "list",
    "upsert",
  ]);
});

test("Episode: Upsert validates pre-flight and sends multipart PUT with optional fields", async () => {
  const node = new Castd();
  const audioBytes = Buffer.from([0x49, 0x44, 0x33, 0x04, 0x00, 0x00]);
  const episode = makeEpisode("ep-2026-12-15");

  const { ctx, authCalls, httpCalls } = createMockExecuteFunctions({
    items: [
      {
        binary: {
          audio: {
            data: "mock",
            mimeType: "audio/mpeg",
            fileName: "daily.mp3",
          },
        },
        binaryBuffers: { audio: audioBytes },
        params: {
          resource: "episode",
          operation: "upsert",
          episodeId: "ep-2026-12-15",
          binaryPropertyName: "audio",
          title: "Daily Briefing",
          additionalFields: {
            description: "Summary notes",
            publishedAt: "2026-12-15T05:00:00Z",
            link: "https://example.com/notes/1",
            explicit: true,
          },
        },
      },
    ],
    onAuthRequest: () => JSON.stringify(episode),
  });

  const result = await node.execute.call(ctx);
  assert.equal(httpCalls.length, 0);
  assert.equal(authCalls.length, 1);

  const req = authCalls[0];
  assert.equal(req.credentialsType, "castdApi");
  assert.equal(req.options.method, "PUT");
  assert.equal(req.options.url, "http://castd:8080/api/episodes/ep-2026-12-15");
  assert.notEqual(req.options.json, true);
  assert.ok(Buffer.isBuffer(req.options.body));

  const contentType = String(req.options.headers?.["Content-Type"] ?? "");
  assert.match(contentType, /^multipart\/form-data; boundary=castd-[0-9a-f]+$/);
  assert.equal(
    req.options.headers?.["Content-Length"],
    String(req.options.body.length),
  );
  assert.equal(req.options.headers?.Accept, "application/json");

  const bodyText = req.options.body.toString("utf8");
  assert.match(bodyText, /name="title"\r\n\r\nDaily Briefing\r\n/);
  assert.match(bodyText, /name="description"\r\n\r\nSummary notes\r\n/);
  assert.match(bodyText, /name="published_at"\r\n\r\n2026-12-15T05:00:00Z\r\n/);
  assert.match(
    bodyText,
    /name="link"\r\n\r\nhttps:\/\/example\.com\/notes\/1\r\n/,
  );
  assert.match(bodyText, /name="explicit"\r\n\r\ntrue\r\n/);
  assert.match(
    bodyText,
    /name="audio"; filename="daily\.mp3"\r\nContent-Type: audio\/mpeg\r\n\r\n/,
  );
  assert.ok(req.options.body.includes(audioBytes));

  assert.deepEqual(result, [[{ json: episode, pairedItem: { item: 0 } }]]);
});

test("Episode: Upsert accepts parsed object response and omits empty additionalFields", async () => {
  const node = new Castd();
  const audioBytes = Buffer.from([0x49, 0x44, 0x33]);
  const episode = makeEpisode("ep-min");

  const { ctx, authCalls } = createMockExecuteFunctions({
    items: [
      {
        binary: {
          data: { data: "mock", mimeType: "audio/mpeg", fileName: "ep.mp3" },
        },
        binaryBuffers: { data: audioBytes },
        params: {
          resource: "episode",
          operation: "upsert",
          episodeId: "ep-min",
          binaryPropertyName: "data",
          title: "Minimal",
          additionalFields: {},
        },
      },
    ],
    onAuthRequest: () => episode,
  });

  const result = await node.execute.call(ctx);
  assert.equal(authCalls.length, 1);
  assert.ok(Buffer.isBuffer(authCalls[0].options.body));
  const bodyText = authCalls[0].options.body.toString("utf8");
  assert.doesNotMatch(bodyText, /name="description"/);
  assert.doesNotMatch(bodyText, /name="published_at"/);
  assert.doesNotMatch(bodyText, /name="link"/);
  assert.doesNotMatch(bodyText, /name="explicit"/);
  assert.deepEqual(result, [[{ json: episode, pairedItem: { item: 0 } }]]);
});

test("Episode: Upsert rejects invalid inputs pre-flight without sending HTTP requests", async () => {
  const node = new Castd();
  const validAudio = Buffer.from([0x49, 0x44, 0x33]);

  const cases: Array<{ label: string; item: MockItemConfig; pattern: RegExp }> =
    [
      {
        label: "invalid episode ID",
        item: {
          binary: {
            data: { data: "m", mimeType: "audio/mpeg" },
          },
          binaryBuffers: { data: validAudio },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "bad..id",
            binaryPropertyName: "data",
            title: "ok",
          },
        },
        pattern: /episode id/i,
      },
      {
        label: "missing binary property",
        item: {
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-1",
            binaryPropertyName: "missing",
            title: "ok",
          },
        },
        pattern: /binary/i,
      },
      {
        label: "empty binary buffer",
        item: {
          binary: {
            data: { data: "m", mimeType: "audio/mpeg" },
          },
          binaryBuffers: { data: Buffer.alloc(0) },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-1",
            binaryPropertyName: "data",
            title: "ok",
          },
        },
        pattern: /empty/i,
      },
      {
        label: "application/json MIME",
        item: {
          binary: {
            data: { data: "m", mimeType: "application/json" },
          },
          binaryBuffers: { data: validAudio },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-1",
            binaryPropertyName: "data",
            title: "ok",
          },
        },
        pattern: /mime/i,
      },
      {
        label: "text/plain MIME",
        item: {
          binary: {
            data: { data: "m", mimeType: "text/plain" },
          },
          binaryBuffers: { data: validAudio },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-1",
            binaryPropertyName: "data",
            title: "ok",
          },
        },
        pattern: /mime/i,
      },
      {
        label: "CR/LF in MIME",
        item: {
          binary: {
            data: { data: "m", mimeType: "audio/mpeg\r\nX-Injected: 1" },
          },
          binaryBuffers: { data: validAudio },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-1",
            binaryPropertyName: "data",
            title: "ok",
          },
        },
        pattern: /mime|control/i,
      },
      {
        label: "blank title",
        item: {
          binary: {
            data: { data: "m", mimeType: "audio/mpeg" },
          },
          binaryBuffers: { data: validAudio },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-1",
            binaryPropertyName: "data",
            title: "   ",
          },
        },
        pattern: /title/i,
      },
    ];

  for (const tc of cases) {
    const { ctx, authCalls, httpCalls } = createMockExecuteFunctions({
      items: [tc.item],
    });
    await assert.rejects(
      () => node.execute.call(ctx),
      (err: unknown) => {
        assert.ok(
          err instanceof NodeOperationError,
          `${tc.label}: expected NodeOperationError`,
        );
        assert.match(err.message, tc.pattern);
        return true;
      },
      tc.label,
    );
    assert.equal(authCalls.length, 0, `${tc.label}: must not send auth HTTP`);
    assert.equal(httpCalls.length, 0, `${tc.label}: must not send plain HTTP`);
  }
});

test("Episode: List emits one item per episode and handles empty arrays", async () => {
  const node = new Castd();
  const ep1 = makeEpisode("ep-1");
  const ep2 = makeEpisode("ep-2");

  const { ctx, authCalls } = createMockExecuteFunctions({
    items: [
      { params: { resource: "episode", operation: "list" } },
      { params: { resource: "episode", operation: "list" } },
    ],
    onAuthRequest: (_cred, _opts, idx) => (idx === 0 ? [ep1, ep2] : []),
  });

  const result = await node.execute.call(ctx);
  assert.equal(authCalls.length, 2);
  assert.equal(authCalls[0].options.method, "GET");
  assert.equal(authCalls[0].options.url, "http://castd:8080/api/episodes");
  assert.equal(authCalls[0].options.json, true);

  assert.deepEqual(result, [
    [
      { json: ep1, pairedItem: { item: 0 } },
      { json: ep2, pairedItem: { item: 0 } },
    ],
  ]);
});

test("Episode: Get validates ID and fetches a single episode", async () => {
  const node = new Castd();
  const ep = makeEpisode("ep-42");

  const { ctx, authCalls } = createMockExecuteFunctions({
    items: [
      { params: { resource: "episode", operation: "get", episodeId: "ep-42" } },
    ],
    onAuthRequest: () => ep,
  });

  const result = await node.execute.call(ctx);
  assert.equal(authCalls.length, 1);
  assert.equal(authCalls[0].options.method, "GET");
  assert.equal(
    authCalls[0].options.url,
    "http://castd:8080/api/episodes/ep-42",
  );
  assert.equal(authCalls[0].options.json, true);
  assert.deepEqual(result, [[{ json: ep, pairedItem: { item: 0 } }]]);

  const bad = createMockExecuteFunctions({
    items: [
      { params: { resource: "episode", operation: "get", episodeId: "../x" } },
    ],
  });
  await assert.rejects(() => node.execute.call(bad.ctx), NodeOperationError);
  assert.equal(bad.authCalls.length, 0);
});

test("Episode: Delete validates ID, handles 204 empty body, and emits confirmation", async () => {
  const node = new Castd();

  const { ctx, authCalls } = createMockExecuteFunctions({
    items: [
      {
        params: {
          resource: "episode",
          operation: "delete",
          episodeId: "ep-delete-me",
        },
      },
    ],
    onAuthRequest: () => "",
  });

  const result = await node.execute.call(ctx);
  assert.equal(authCalls.length, 1);
  assert.equal(authCalls[0].options.method, "DELETE");
  assert.equal(
    authCalls[0].options.url,
    "http://castd:8080/api/episodes/ep-delete-me",
  );
  assert.notEqual(authCalls[0].options.json, true);
  assert.deepEqual(result, [
    [{ json: { deleted: true, id: "ep-delete-me" }, pairedItem: { item: 0 } }],
  ]);

  const bad = createMockExecuteFunctions({
    items: [
      {
        params: { resource: "episode", operation: "delete", episodeId: ".bad" },
      },
    ],
  });
  await assert.rejects(() => node.execute.call(bad.ctx), NodeOperationError);
  assert.equal(bad.authCalls.length, 0);
});

test("System: Health Check calls GET /healthz without authentication", async () => {
  const node = new Castd();

  const { ctx, authCalls, httpCalls } = createMockExecuteFunctions({
    items: [{ params: { resource: "system", operation: "healthCheck" } }],
    onHttpRequest: () => ({ status: "ok" }),
  });

  const result = await node.execute.call(ctx);
  assert.equal(authCalls.length, 0);
  assert.equal(httpCalls.length, 1);
  assert.equal(httpCalls[0].method, "GET");
  assert.equal(httpCalls[0].url, "http://castd:8080/healthz");
  assert.equal(httpCalls[0].json, true);
  assert.deepEqual(result, [
    [{ json: { status: "ok" }, pairedItem: { item: 0 } }],
  ]);
});

test("API errors throw NodeApiError with statusCode and code when continueOnFail is false", async () => {
  const node = new Castd();

  const cases = [
    { status: 401, code: "unauthorized", message: "missing or invalid token" },
    { status: 404, code: "not_found", message: "episode not found" },
    { status: 413, code: "payload_too_large", message: "upload too large" },
    {
      status: 415,
      code: "unsupported_media_type",
      message: "Content-Type must be multipart/form-data",
    },
    { status: 422, code: "invalid_mp3", message: "invalid MP3 stream" },
    {
      status: 503,
      code: "storage_unavailable",
      message: "data directory is not accessible",
    },
  ];

  for (const tc of cases) {
    const isHealth = tc.status === 503;
    const { ctx } = createMockExecuteFunctions({
      items: [
        isHealth
          ? { params: { resource: "system", operation: "healthCheck" } }
          : {
              params: {
                resource: "episode",
                operation: "get",
                episodeId: "ep-1",
              },
            },
      ],
      onAuthRequest: () => {
        throw {
          response: {
            statusCode: tc.status,
            body: { error: { code: tc.code, message: tc.message } },
          },
        };
      },
      onHttpRequest: () => {
        throw {
          response: {
            statusCode: tc.status,
            body: { error: { code: tc.code, message: tc.message } },
          },
        };
      },
    });

    await assert.rejects(
      () => node.execute.call(ctx),
      (err: unknown) => {
        assert.ok(err instanceof NodeApiError, `HTTP ${tc.status}`);
        assert.equal(err.httpCode, String(tc.status));
        assert.match(err.message, new RegExp(String(tc.status)));
        assert.match(err.message, new RegExp(tc.code));
        assert.match(err.message, new RegExp(tc.message));
        return true;
      },
    );
  }
});

test("multi-item execution preserves pairedItem and handles continueOnFail", async () => {
  const node = new Castd();
  const ep0 = makeEpisode("ep-0");
  const ep2 = makeEpisode("ep-2");

  const { ctx } = createMockExecuteFunctions({
    continueOnFail: true,
    items: [
      { params: { resource: "episode", operation: "get", episodeId: "ep-0" } },
      { params: { resource: "episode", operation: "get", episodeId: "ep-1" } },
      { params: { resource: "episode", operation: "get", episodeId: "ep-2" } },
      {
        params: { resource: "episode", operation: "get", episodeId: "bad..id" },
      },
    ],
    onAuthRequest: (_cred, opts) => {
      if (opts.url.endsWith("/ep-0")) return ep0;
      if (opts.url.endsWith("/ep-1")) {
        throw {
          response: {
            statusCode: 404,
            body: {
              error: { code: "not_found", message: "episode not found" },
            },
          },
        };
      }
      return ep2;
    },
  });

  const result = await node.execute.call(ctx);
  assert.equal(result.length, 1);
  assert.equal(result[0].length, 4);
  assert.deepEqual(result[0][0], { json: ep0, pairedItem: { item: 0 } });
  assert.deepEqual(result[0][1].pairedItem, { item: 1 });
  assert.equal(result[0][1].json.statusCode, 404);
  assert.equal(result[0][1].json.code, "not_found");
  assert.match(String(result[0][1].json.error), /episode not found/);
  assert.deepEqual(result[0][2], { json: ep2, pairedItem: { item: 2 } });
  assert.deepEqual(result[0][3].pairedItem, { item: 3 });
  assert.match(String(result[0][3].json.error), /episode id/i);
});

test("empty input returns an empty item list", async () => {
  const node = new Castd();
  const { ctx, authCalls, httpCalls } = createMockExecuteFunctions({
    items: [],
  });

  const result = await node.execute.call(ctx);
  assert.deepEqual(result, [[]]);
  assert.equal(authCalls.length, 0);
  assert.equal(httpCalls.length, 0);
});
