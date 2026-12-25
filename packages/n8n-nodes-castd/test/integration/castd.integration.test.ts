import assert from "node:assert/strict";
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, describe, test } from "node:test";
import {
  type IBinaryData,
  type ICredentialTestRequest,
  type ICredentialType,
  type IDataObject,
  type IExecuteFunctions,
  type IHttpRequestOptions,
  type INode,
  type INodeExecutionData,
  type INodeType,
  NodeApiError,
  NodeOperationError,
} from "n8n-workflow";

interface CastdNodeInstance extends INodeType {
  execute(this: IExecuteFunctions): Promise<INodeExecutionData[][]>;
}

interface CastdCredentialInstance extends ICredentialType {
  test: ICredentialTestRequest;
}

interface PackageManifest {
  main: string;
  n8n: {
    nodes: string[];
    credentials: string[];
  };
}

interface RecordedRequest {
  method: string;
  url: string;
  status: number;
  authenticated: boolean;
}

interface LiveCastdServer {
  baseUrl: string;
  dataDir: string;
  apiToken: string;
  process: ChildProcess;
  tempDirs: string[];
}

interface MockItemConfig {
  json?: IDataObject;
  binary?: Record<string, IBinaryData>;
  binaryBuffers?: Record<string, Buffer>;
  params?: Record<string, unknown>;
}

const VALID_TOKEN = "integration-test-token";
const INVALID_TOKEN = "invalid-integration-token";
const PUBLIC_BASE_URL = "https://podcast.example.com";
const SAMPLE_MP3_SIZE_BYTES = 4056;
const EPISODE_ID = "ep-2026-12-15";

const TEST_NODE: INode = {
  id: "castd-integration-node-1",
  name: "castd",
  type: "n8n-nodes-castd.castd",
  typeVersion: 1,
  position: [0, 0],
  parameters: {},
};

const packageRoot = path.resolve(__dirname, "..");
const repoRoot = path.resolve(packageRoot, "../..");
const manifest = JSON.parse(
  fs.readFileSync(path.join(packageRoot, "package.json"), "utf8"),
) as PackageManifest;

const mainModule = require(path.join(packageRoot, manifest.main)) as {
  PACKAGE_NAME: string;
  Castd: new () => CastdNodeInstance;
  CastdApi: new () => CastdCredentialInstance;
};
const nodeModule = require(path.join(packageRoot, manifest.n8n.nodes[0])) as {
  Castd: new () => CastdNodeInstance;
};
const credentialModule = require(
  path.join(packageRoot, manifest.n8n.credentials[0]),
) as {
  CastdApi: new () => CastdCredentialInstance;
};

const sampleMp3Path = path.join(repoRoot, "test/smoke/sample.mp3");
const sampleMp3Buffer = fs.readFileSync(sampleMp3Path);

async function startLiveCastd(): Promise<LiveCastdServer> {
  const tempDirs: string[] = [];
  let binPath = process.env.CASTD_BIN?.trim() ?? "";

  if (binPath === "") {
    const buildDir = fs.mkdtempSync(path.join(os.tmpdir(), "castd-int-bin-"));
    tempDirs.push(buildDir);
    binPath = path.join(
      buildDir,
      process.platform === "win32" ? "castd.exe" : "castd",
    );
    execFileSync("go", ["build", "-o", binPath, "./cmd/castd"], {
      cwd: repoRoot,
      stdio: "pipe",
    });
  }

  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "castd-int-data-"));
  tempDirs.push(dataDir);

  const child = spawn(binPath, [], {
    env: {
      ...process.env,
      CASTD_DATA_DIR: dataDir,
      CASTD_LISTEN_ADDR: "127.0.0.1:0",
      CASTD_PUBLIC_BASE_URL: PUBLIC_BASE_URL,
      CASTD_PODCAST_TITLE: "Integration Test Podcast",
      CASTD_PODCAST_DESCRIPTION: "Live castd integration test feed",
      CASTD_API_TOKEN: VALID_TOKEN,
    },
    stdio: ["ignore", "pipe", "pipe"],
  });

  const addr = await waitForListeningAddress(child, 10_000);

  return {
    baseUrl: `http://${addr}`,
    dataDir,
    apiToken: VALID_TOKEN,
    process: child,
    tempDirs,
  };
}

function waitForListeningAddress(
  child: ChildProcess,
  timeoutMs: number,
): Promise<string> {
  return new Promise((resolve, reject) => {
    let settled = false;
    let lineBuffer = "";
    const stderrLines: string[] = [];

    const finish = (fn: () => void) => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(timer);
      child.stderr?.off("data", onData);
      child.off("exit", onExit);
      child.off("error", onError);
      fn();
    };

    const timer = setTimeout(() => {
      finish(() => {
        reject(
          new Error(
            `Timed out waiting for castd to listen after ${timeoutMs}ms. stderr:\n${stderrLines.join("\n")}`,
          ),
        );
      });
    }, timeoutMs);

    const processLine = (line: string) => {
      const trimmed = line.trim();
      if (trimmed === "") {
        return;
      }
      stderrLines.push(trimmed);
      try {
        const entry = JSON.parse(trimmed) as { msg?: unknown; addr?: unknown };
        if (
          entry.msg === "castd listening" &&
          typeof entry.addr === "string" &&
          entry.addr !== ""
        ) {
          finish(() => resolve(entry.addr as string));
        }
      } catch {
        // Ignore non-JSON log lines while waiting for readiness.
      }
    };

    const onData = (chunk: Buffer | string) => {
      lineBuffer += chunk.toString();
      const lines = lineBuffer.split(/\r?\n/);
      lineBuffer = lines.pop() ?? "";
      for (const line of lines) {
        processLine(line);
      }
    };

    const onExit = (code: number | null, signal: NodeJS.Signals | null) => {
      if (lineBuffer !== "") {
        processLine(lineBuffer);
        lineBuffer = "";
      }
      finish(() => {
        reject(
          new Error(
            `castd exited before listening (code=${String(code)}, signal=${String(signal)}). stderr:\n${stderrLines.join("\n")}`,
          ),
        );
      });
    };

    const onError = (error: Error) => {
      finish(() => reject(error));
    };

    child.stderr?.on("data", onData);
    child.on("exit", onExit);
    child.on("error", onError);
  });
}

async function stopLiveCastd(server: LiveCastdServer): Promise<void> {
  const { process: child, tempDirs } = server;

  if (child.exitCode === null && child.signalCode === null) {
    await new Promise<void>((resolve) => {
      const forceTimer = setTimeout(() => {
        if (child.exitCode === null && child.signalCode === null) {
          child.kill("SIGKILL");
        }
      }, 5_000);

      child.once("exit", () => {
        clearTimeout(forceTimer);
        resolve();
      });
      child.kill("SIGTERM");
    });
  }

  for (const dir of tempDirs) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

async function executeLiveHttpRequest(
  options: IHttpRequestOptions,
  authenticated: boolean,
  apiToken: string | undefined,
  requests: RecordedRequest[],
): Promise<unknown> {
  const headers = new Headers();
  if (options.headers) {
    for (const [key, value] of Object.entries(options.headers)) {
      if (value !== undefined) {
        headers.set(key, String(value));
      }
    }
  }
  if (authenticated) {
    headers.set("Authorization", `Bearer ${apiToken ?? ""}`);
  }

  let body: BodyInit | undefined;
  if (Buffer.isBuffer(options.body)) {
    body = new Uint8Array(options.body);
  } else if (typeof options.body === "string") {
    body = options.body;
  }

  const method = String(options.method ?? "GET");
  const response = await fetch(options.url, {
    method,
    headers,
    body,
  });

  requests.push({
    method,
    url: options.url,
    status: response.status,
    authenticated,
  });

  const rawText = await response.text();
  const contentType = response.headers.get("content-type") ?? "";
  const isJson = contentType.includes("application/json");

  if (!response.ok) {
    let parsedBody: unknown = rawText;
    if (isJson && rawText.trim() !== "") {
      try {
        parsedBody = JSON.parse(rawText);
      } catch {
        parsedBody = rawText;
      }
    }
    throw {
      statusCode: response.status,
      response: {
        statusCode: response.status,
        body: parsedBody,
      },
    };
  }

  if (response.status === 204 || rawText === "") {
    return "";
  }
  if (options.json === true) {
    return JSON.parse(rawText) as unknown;
  }
  return rawText;
}

function createLiveExecuteFunctions(
  baseUrl: string,
  apiToken: string,
  items: MockItemConfig[],
): {
  ctx: IExecuteFunctions;
  requests: RecordedRequest[];
} {
  const requests: RecordedRequest[] = [];

  const executionItems: INodeExecutionData[] = items.map((item) => ({
    json: item.json ?? {},
    ...(item.binary ? { binary: item.binary } : {}),
  }));

  const ctx = {
    getInputData: () => executionItems,
    getCredentials: async (name: string) => {
      assert.equal(name, "castdApi");
      return { baseUrl, apiToken };
    },
    getNode: () => TEST_NODE,
    continueOnFail: () => false,
    getNodeParameter: (
      parameterName: string,
      itemIndex: number,
      fallbackValue?: unknown,
    ) => {
      const params = items[itemIndex]?.params ?? {};
      if (parameterName in params) {
        return params[parameterName];
      }
      return fallbackValue;
    },
    helpers: {
      assertBinaryData: (itemIndex: number, propertyName: string) => {
        const binary = items[itemIndex]?.binary?.[propertyName];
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
        const buf = items[itemIndex]?.binaryBuffers?.[propertyName];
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
        assert.equal(credentialsType, "castdApi");
        return await executeLiveHttpRequest(options, true, apiToken, requests);
      },
      httpRequest: async (options: IHttpRequestOptions) => {
        return await executeLiveHttpRequest(
          options,
          false,
          undefined,
          requests,
        );
      },
    },
  } as unknown as IExecuteFunctions;

  return { ctx, requests };
}

describe("n8n-nodes-castd live castd integration", () => {
  let server: LiveCastdServer;
  let createdAt: string;

  before(async () => {
    assert.equal(sampleMp3Buffer.length, SAMPLE_MP3_SIZE_BYTES);
    server = await startLiveCastd();
  });

  after(async () => {
    if (server) {
      await stopLiveCastd(server);
    }
  });

  test("built package entrypoints expose Castd and CastdApi and credential test verifies auth", async () => {
    assert.equal(mainModule.PACKAGE_NAME, "n8n-nodes-castd");
    assert.equal(typeof mainModule.Castd, "function");
    assert.equal(typeof mainModule.CastdApi, "function");
    assert.equal(typeof nodeModule.Castd, "function");
    assert.equal(typeof credentialModule.CastdApi, "function");

    const credential = new credentialModule.CastdApi();
    assert.equal(credential.name, "castdApi");
    assert.deepEqual(credential.authenticate, {
      type: "generic",
      properties: {
        headers: {
          Authorization: "=Bearer {{$credentials.apiToken}}",
        },
      },
    });
    assert.equal(credential.test?.request.method, "GET");
    assert.equal(credential.test?.request.url, "/api/episodes");
    assert.equal(
      credential.test?.request.baseURL,
      '={{$credentials.baseUrl.replace(/\\/+$/, "")}}',
    );

    const testPath = credential.test?.request.url ?? "";
    const validRequests: RecordedRequest[] = [];
    const validResult = await executeLiveHttpRequest(
      { method: "GET", url: `${server.baseUrl}${testPath}`, json: true },
      true,
      server.apiToken,
      validRequests,
    );
    assert.equal(validRequests[0]?.status, 200);
    assert.deepEqual(validResult, []);

    const invalidRequests: RecordedRequest[] = [];
    await assert.rejects(
      () =>
        executeLiveHttpRequest(
          { method: "GET", url: `${server.baseUrl}${testPath}`, json: true },
          true,
          INVALID_TOKEN,
          invalidRequests,
        ),
      (err: unknown) => {
        const apiErr = err as {
          statusCode?: number;
          response?: { body?: { error?: { code?: string } } };
        };
        assert.equal(apiErr.statusCode, 401);
        assert.equal(apiErr.response?.body?.error?.code, "unauthorized");
        return true;
      },
    );
    assert.equal(invalidRequests[0]?.status, 401);
  });

  test("System: Health Check calls GET /healthz without authentication", async () => {
    const node = new nodeModule.Castd();
    const { ctx, requests } = createLiveExecuteFunctions(
      server.baseUrl,
      server.apiToken,
      [{ params: { resource: "system", operation: "healthCheck" } }],
    );

    const result = await node.execute.call(ctx);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].method, "GET");
    assert.equal(requests[0].status, 200);
    assert.equal(requests[0].authenticated, false);
    assert.deepEqual(result, [
      [{ json: { status: "ok" }, pairedItem: { item: 0 } }],
    ]);
  });

  test("Episode: Upsert creates an episode (201) and writes MP3 and feed.xml", async () => {
    const node = new nodeModule.Castd();
    const { ctx, requests } = createLiveExecuteFunctions(
      server.baseUrl,
      server.apiToken,
      [
        {
          binary: {
            data: {
              data: "live",
              mimeType: "audio/mpeg",
              fileName: "sample.mp3",
            },
          },
          binaryBuffers: { data: sampleMp3Buffer },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: EPISODE_ID,
            binaryPropertyName: "data",
            title: "Daily Briefing",
            additionalFields: {
              description: "Initial episode notes",
              publishedAt: "2026-12-15T05:00:00Z",
              link: "https://example.com/notes/1",
              explicit: true,
            },
          },
        },
      ],
    );

    const result = await node.execute.call(ctx);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].method, "PUT");
    assert.equal(requests[0].status, 201);
    assert.equal(requests[0].authenticated, true);

    const episode = result[0][0].json;
    assert.equal(episode.id, EPISODE_ID);
    assert.equal(episode.title, "Daily Briefing");
    assert.equal(episode.description, "Initial episode notes");
    assert.equal(episode.published_at, "2026-12-15T05:00:00Z");
    assert.equal(episode.duration_seconds, 1);
    assert.equal(episode.size_bytes, SAMPLE_MP3_SIZE_BYTES);
    assert.equal(
      episode.enclosure_url,
      `${PUBLIC_BASE_URL}/episodes/${EPISODE_ID}.mp3`,
    );
    assert.equal(episode.link, "https://example.com/notes/1");
    assert.equal(episode.explicit, true);
    assert.equal(typeof episode.created_at, "string");
    assert.equal(typeof episode.updated_at, "string");
    createdAt = String(episode.created_at);

    assert.ok(
      fs.existsSync(path.join(server.dataDir, "episodes", `${EPISODE_ID}.mp3`)),
    );
    assert.ok(fs.existsSync(path.join(server.dataDir, "feed.xml")));
  });

  test("Episode: Upsert idempotently replaces an existing episode (200)", async () => {
    const node = new nodeModule.Castd();
    const { ctx, requests } = createLiveExecuteFunctions(
      server.baseUrl,
      server.apiToken,
      [
        {
          binary: {
            data: {
              data: "live",
              mimeType: "audio/mpeg",
              fileName: "sample.mp3",
            },
          },
          binaryBuffers: { data: sampleMp3Buffer },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: EPISODE_ID,
            binaryPropertyName: "data",
            title: "Daily Briefing (Updated)",
            additionalFields: {
              description: "Updated episode notes",
            },
          },
        },
      ],
    );

    const result = await node.execute.call(ctx);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].method, "PUT");
    assert.equal(requests[0].status, 200);
    assert.equal(requests[0].authenticated, true);

    const episode = result[0][0].json;
    assert.equal(episode.id, EPISODE_ID);
    assert.equal(episode.title, "Daily Briefing (Updated)");
    assert.equal(episode.description, "Updated episode notes");
    assert.equal(episode.created_at, createdAt);
    assert.equal(episode.link, undefined);
    assert.equal(episode.explicit, undefined);
  });

  test("Episode: List returns the updated episode (200)", async () => {
    const node = new nodeModule.Castd();
    const { ctx, requests } = createLiveExecuteFunctions(
      server.baseUrl,
      server.apiToken,
      [{ params: { resource: "episode", operation: "list" } }],
    );

    const result = await node.execute.call(ctx);
    assert.equal(requests.length, 1);
    assert.equal(requests[0].method, "GET");
    assert.equal(requests[0].status, 200);
    assert.equal(result[0].length, 1);
    assert.equal(result[0][0].json.id, EPISODE_ID);
    assert.equal(result[0][0].json.title, "Daily Briefing (Updated)");
  });

  test("Episode: Get returns the episode (200) and reports 404 for missing IDs", async () => {
    const node = new nodeModule.Castd();
    const found = createLiveExecuteFunctions(server.baseUrl, server.apiToken, [
      {
        params: {
          resource: "episode",
          operation: "get",
          episodeId: EPISODE_ID,
        },
      },
    ]);

    const result = await node.execute.call(found.ctx);
    assert.equal(found.requests.length, 1);
    assert.equal(found.requests[0].status, 200);
    assert.equal(result[0][0].json.id, EPISODE_ID);
    assert.equal(result[0][0].json.description, "Updated episode notes");

    const missing = createLiveExecuteFunctions(
      server.baseUrl,
      server.apiToken,
      [
        {
          params: {
            resource: "episode",
            operation: "get",
            episodeId: "ep-does-not-exist",
          },
        },
      ],
    );
    await assert.rejects(
      () => node.execute.call(missing.ctx),
      (err: unknown) => {
        assert.ok(err instanceof NodeApiError);
        assert.equal(err.httpCode, "404");
        assert.match(err.message, /not_found/);
        return true;
      },
    );
    assert.equal(missing.requests[0]?.status, 404);
  });

  test("Episode: Delete removes the episode (204) and clears it from list and get", async () => {
    const node = new nodeModule.Castd();
    const del = createLiveExecuteFunctions(server.baseUrl, server.apiToken, [
      {
        params: {
          resource: "episode",
          operation: "delete",
          episodeId: EPISODE_ID,
        },
      },
    ]);

    const delResult = await node.execute.call(del.ctx);
    assert.equal(del.requests.length, 1);
    assert.equal(del.requests[0].method, "DELETE");
    assert.equal(del.requests[0].status, 204);
    assert.deepEqual(delResult, [
      [{ json: { deleted: true, id: EPISODE_ID }, pairedItem: { item: 0 } }],
    ]);

    const list = createLiveExecuteFunctions(server.baseUrl, server.apiToken, [
      { params: { resource: "episode", operation: "list" } },
    ]);
    const listResult = await node.execute.call(list.ctx);
    assert.equal(list.requests[0]?.status, 200);
    assert.deepEqual(listResult, [[]]);

    const get = createLiveExecuteFunctions(server.baseUrl, server.apiToken, [
      {
        params: {
          resource: "episode",
          operation: "get",
          episodeId: EPISODE_ID,
        },
      },
    ]);
    await assert.rejects(
      () => node.execute.call(get.ctx),
      (err: unknown) => {
        assert.ok(err instanceof NodeApiError);
        assert.equal(err.httpCode, "404");
        return true;
      },
    );
    assert.equal(get.requests[0]?.status, 404);
  });

  test("invalid Bearer token is rejected with 401", async () => {
    const node = new nodeModule.Castd();

    const list = createLiveExecuteFunctions(server.baseUrl, INVALID_TOKEN, [
      { params: { resource: "episode", operation: "list" } },
    ]);
    await assert.rejects(
      () => node.execute.call(list.ctx),
      (err: unknown) => {
        assert.ok(err instanceof NodeApiError);
        assert.equal(err.httpCode, "401");
        assert.match(err.message, /unauthorized/);
        return true;
      },
    );
    assert.equal(list.requests[0]?.status, 401);

    const upsert = createLiveExecuteFunctions(server.baseUrl, INVALID_TOKEN, [
      {
        binary: {
          data: {
            data: "live",
            mimeType: "audio/mpeg",
            fileName: "sample.mp3",
          },
        },
        binaryBuffers: { data: sampleMp3Buffer },
        params: {
          resource: "episode",
          operation: "upsert",
          episodeId: "ep-unauth",
          binaryPropertyName: "data",
          title: "Unauthorized Episode",
        },
      },
    ]);
    await assert.rejects(
      () => node.execute.call(upsert.ctx),
      (err: unknown) => {
        assert.ok(err instanceof NodeApiError);
        assert.equal(err.httpCode, "401");
        assert.match(err.message, /unauthorized/);
        return true;
      },
    );
    assert.equal(upsert.requests[0]?.status, 401);
  });

  test("invalid MIME types are rejected pre-flight without HTTP requests", async () => {
    const node = new nodeModule.Castd();

    for (const mimeType of ["application/json", "text/plain"]) {
      const { ctx, requests } = createLiveExecuteFunctions(
        server.baseUrl,
        server.apiToken,
        [
          {
            binary: {
              data: {
                data: "live",
                mimeType,
                fileName: "bad.txt",
              },
            },
            binaryBuffers: { data: sampleMp3Buffer },
            params: {
              resource: "episode",
              operation: "upsert",
              episodeId: "ep-bad-mime",
              binaryPropertyName: "data",
              title: "Bad MIME",
            },
          },
        ],
      );

      await assert.rejects(
        () => node.execute.call(ctx),
        (err: unknown) => {
          assert.ok(err instanceof NodeOperationError);
          assert.match(err.message, /mime/i);
          return true;
        },
      );
      assert.equal(requests.length, 0);
    }
  });

  test("non-MP3 payload is rejected by live castd with 422 invalid_mp3", async () => {
    const node = new nodeModule.Castd();
    const { ctx, requests } = createLiveExecuteFunctions(
      server.baseUrl,
      server.apiToken,
      [
        {
          binary: {
            data: {
              data: "live",
              mimeType: "audio/mpeg",
              fileName: "corrupt.mp3",
            },
          },
          binaryBuffers: { data: Buffer.from("not a valid mp3 stream") },
          params: {
            resource: "episode",
            operation: "upsert",
            episodeId: "ep-invalid-mp3",
            binaryPropertyName: "data",
            title: "Invalid MP3",
          },
        },
      ],
    );

    await assert.rejects(
      () => node.execute.call(ctx),
      (err: unknown) => {
        assert.ok(err instanceof NodeApiError);
        assert.equal(err.httpCode, "422");
        assert.match(err.message, /invalid_mp3/);
        return true;
      },
    );
    assert.equal(requests.length, 1);
    assert.equal(requests[0].status, 422);
  });
});
