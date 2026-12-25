import {
  type IDataObject,
  type IExecuteFunctions,
  type IHttpRequestOptions,
  type INode,
  type INodeExecutionData,
  type INodeType,
  type INodeTypeDescription,
  type JsonObject,
  NodeApiError,
  NodeConnectionTypes,
  NodeOperationError,
} from "n8n-workflow";
import { CastdApiError, parseCastdError } from "../../client/errors";
import { buildEpisodeUpsertMultipart } from "../../client/multipart";
import { normalizeBaseUrl, validateEpisodeId } from "../../client/validation";

interface AdditionalUpsertFields {
  description?: string;
  publishedAt?: string;
  link?: string;
  explicit?: boolean;
}

function isPlainRecord(value: unknown): value is IDataObject {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function parseJsonResponse(raw: unknown): IDataObject {
  if (typeof raw === "string") {
    const trimmed = raw.trim();
    if (trimmed === "") {
      throw new Error("castd API returned an empty response body");
    }
    const parsed: unknown = JSON.parse(trimmed);
    if (!isPlainRecord(parsed)) {
      throw new Error("castd API returned an unexpected non-object response");
    }
    return parsed;
  }
  if (!isPlainRecord(raw)) {
    throw new Error("castd API returned an unexpected non-object response");
  }
  return raw;
}

function toNodeApiError(
  node: INode,
  parsed: CastdApiError,
  itemIndex: number,
): NodeApiError {
  const payload: JsonObject = {
    message: parsed.message,
    ...(parsed.statusCode !== undefined
      ? { statusCode: parsed.statusCode }
      : {}),
    ...(parsed.code !== undefined ? { code: parsed.code } : {}),
    ...(parsed.apiMessage !== undefined
      ? { apiMessage: parsed.apiMessage }
      : {}),
  };

  return new NodeApiError(node, payload, {
    message: parsed.message,
    description: parsed.apiMessage,
    httpCode:
      parsed.statusCode !== undefined ? String(parsed.statusCode) : undefined,
    itemIndex,
  });
}

async function callAuthenticatedApi(
  ctx: IExecuteFunctions,
  options: IHttpRequestOptions,
): Promise<unknown> {
  try {
    return await ctx.helpers.httpRequestWithAuthentication.call(
      ctx,
      "castdApi",
      options,
    );
  } catch (error) {
    throw parseCastdError(error);
  }
}

async function callPublicApi(
  ctx: IExecuteFunctions,
  options: IHttpRequestOptions,
): Promise<unknown> {
  try {
    return await ctx.helpers.httpRequest.call(ctx, options);
  } catch (error) {
    throw parseCastdError(error);
  }
}

export class Castd implements INodeType {
  description: INodeTypeDescription = {
    displayName: "castd",
    name: "castd",
    icon: "fa:podcast",
    group: ["transform"],
    version: 1,
    subtitle: '={{$parameter["resource"] + ": " + $parameter["operation"]}}',
    description:
      "Manage private podcast episodes through the castd management API",
    defaults: {
      name: "castd",
    },
    inputs: [NodeConnectionTypes.Main],
    outputs: [NodeConnectionTypes.Main],
    credentials: [
      {
        name: "castdApi",
        required: true,
      },
    ],
    properties: [
      {
        displayName: "Resource",
        name: "resource",
        type: "options",
        noDataExpression: true,
        options: [
          {
            name: "Episode",
            value: "episode",
          },
          {
            name: "System",
            value: "system",
          },
        ],
        default: "episode",
      },
      {
        displayName: "Operation",
        name: "operation",
        type: "options",
        noDataExpression: true,
        displayOptions: {
          show: {
            resource: ["episode"],
          },
        },
        options: [
          {
            name: "Upsert",
            value: "upsert",
            description: "Create or replace an episode",
            action: "Create or replace an episode",
          },
          {
            name: "List",
            value: "list",
            description: "List all episodes",
            action: "List all episodes",
          },
          {
            name: "Get",
            value: "get",
            description: "Get a single episode",
            action: "Get an episode",
          },
          {
            name: "Delete",
            value: "delete",
            description: "Delete an episode",
            action: "Delete an episode",
          },
        ],
        default: "upsert",
      },
      {
        displayName: "Operation",
        name: "operation",
        type: "options",
        noDataExpression: true,
        displayOptions: {
          show: {
            resource: ["system"],
          },
        },
        options: [
          {
            name: "Health Check",
            value: "healthCheck",
            description: "Check daemon health via GET /healthz",
            action: "Check daemon health",
          },
        ],
        default: "healthCheck",
      },
      {
        displayName: "Episode ID",
        name: "episodeId",
        type: "string",
        required: true,
        default: "",
        placeholder: "ep-2026-12-15",
        description:
          "Episode identifier matching ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ without '..'",
        displayOptions: {
          show: {
            resource: ["episode"],
            operation: ["upsert", "get", "delete"],
          },
        },
      },
      {
        displayName: "Input Binary Field",
        name: "binaryPropertyName",
        type: "string",
        required: true,
        default: "data",
        description: "Name of the binary property containing the MP3 audio",
        displayOptions: {
          show: {
            resource: ["episode"],
            operation: ["upsert"],
          },
        },
      },
      {
        displayName: "Title",
        name: "title",
        type: "string",
        required: true,
        default: "",
        description: "Episode title (1 to 500 characters)",
        displayOptions: {
          show: {
            resource: ["episode"],
            operation: ["upsert"],
          },
        },
      },
      {
        displayName: "Additional Fields",
        name: "additionalFields",
        type: "collection",
        placeholder: "Add Field",
        default: {},
        displayOptions: {
          show: {
            resource: ["episode"],
            operation: ["upsert"],
          },
        },
        options: [
          {
            displayName: "Description",
            name: "description",
            type: "string",
            typeOptions: {
              rows: 4,
            },
            default: "",
            description: "Episode description (up to 16,384 characters)",
          },
          {
            displayName: "Published At",
            name: "publishedAt",
            type: "string",
            default: "",
            placeholder: "2026-12-15T05:00:00Z",
            description: "Optional RFC 3339 publication timestamp",
          },
          {
            displayName: "Link",
            name: "link",
            type: "string",
            default: "",
            placeholder: "https://example.com/notes/1",
            description: "Optional external http(s) link (up to 2,048 chars)",
          },
          {
            displayName: "Explicit",
            name: "explicit",
            type: "boolean",
            default: false,
            description: "Whether the episode contains explicit content",
          },
        ],
      },
    ],
  };

  async execute(this: IExecuteFunctions): Promise<INodeExecutionData[][]> {
    const items = this.getInputData();
    if (items.length === 0) {
      return [[]];
    }

    let baseUrl: string;
    try {
      const credentials = await this.getCredentials("castdApi");
      baseUrl = normalizeBaseUrl(String(credentials.baseUrl ?? ""));
    } catch (error) {
      throw error instanceof NodeOperationError
        ? error
        : new NodeOperationError(
            this.getNode(),
            error instanceof Error ? error : String(error),
          );
    }

    const returnData: INodeExecutionData[] = [];

    for (let itemIndex = 0; itemIndex < items.length; itemIndex += 1) {
      try {
        const resource = this.getNodeParameter("resource", itemIndex) as string;
        const operation = this.getNodeParameter(
          "operation",
          itemIndex,
        ) as string;

        if (resource === "episode") {
          if (operation === "upsert") {
            const episodeId = validateEpisodeId(
              this.getNodeParameter("episodeId", itemIndex) as string,
            );
            const binaryPropertyName = (
              this.getNodeParameter("binaryPropertyName", itemIndex) as string
            ).trim();
            if (binaryPropertyName === "") {
              throw new Error("binary property name must not be empty");
            }

            const binaryMetadata = this.helpers.assertBinaryData(
              itemIndex,
              binaryPropertyName,
            );
            const audioData = await this.helpers.getBinaryDataBuffer(
              itemIndex,
              binaryPropertyName,
            );

            const title = this.getNodeParameter("title", itemIndex) as string;
            const additionalFields = (this.getNodeParameter(
              "additionalFields",
              itemIndex,
              {},
            ) ?? {}) as AdditionalUpsertFields;

            const payload = buildEpisodeUpsertMultipart({
              audio: {
                data: audioData,
                mimeType: binaryMetadata.mimeType,
                fileName: binaryMetadata.fileName,
              },
              title,
              description: additionalFields.description,
              publishedAt: additionalFields.publishedAt,
              link: additionalFields.link,
              explicit: additionalFields.explicit,
            });

            const rawResponse = await callAuthenticatedApi(this, {
              method: "PUT",
              url: `${baseUrl}/api/episodes/${encodeURIComponent(episodeId)}`,
              headers: {
                "Content-Type": payload.contentType,
                "Content-Length": String(payload.contentLength),
                Accept: "application/json",
              },
              body: payload.body,
            });

            returnData.push({
              json: parseJsonResponse(rawResponse),
              pairedItem: { item: itemIndex },
            });
          } else if (operation === "list") {
            const rawResponse = await callAuthenticatedApi(this, {
              method: "GET",
              url: `${baseUrl}/api/episodes`,
              json: true,
            });

            if (!Array.isArray(rawResponse)) {
              throw new Error("castd API returned a non-array episode list");
            }

            for (const entry of rawResponse) {
              if (!isPlainRecord(entry)) {
                throw new Error(
                  "castd API returned an invalid episode list entry",
                );
              }
              returnData.push({
                json: entry,
                pairedItem: { item: itemIndex },
              });
            }
          } else if (operation === "get") {
            const episodeId = validateEpisodeId(
              this.getNodeParameter("episodeId", itemIndex) as string,
            );
            const rawResponse = await callAuthenticatedApi(this, {
              method: "GET",
              url: `${baseUrl}/api/episodes/${encodeURIComponent(episodeId)}`,
              json: true,
            });

            returnData.push({
              json: parseJsonResponse(rawResponse),
              pairedItem: { item: itemIndex },
            });
          } else if (operation === "delete") {
            const episodeId = validateEpisodeId(
              this.getNodeParameter("episodeId", itemIndex) as string,
            );
            await callAuthenticatedApi(this, {
              method: "DELETE",
              url: `${baseUrl}/api/episodes/${encodeURIComponent(episodeId)}`,
            });

            returnData.push({
              json: { deleted: true, id: episodeId },
              pairedItem: { item: itemIndex },
            });
          } else {
            throw new NodeOperationError(
              this.getNode(),
              `Unsupported episode operation "${operation}"`,
              { itemIndex },
            );
          }
        } else if (resource === "system") {
          if (operation === "healthCheck") {
            const rawResponse = await callPublicApi(this, {
              method: "GET",
              url: `${baseUrl}/healthz`,
              json: true,
            });

            returnData.push({
              json: parseJsonResponse(rawResponse),
              pairedItem: { item: itemIndex },
            });
          } else {
            throw new NodeOperationError(
              this.getNode(),
              `Unsupported system operation "${operation}"`,
              { itemIndex },
            );
          }
        } else {
          throw new NodeOperationError(
            this.getNode(),
            `Unsupported resource "${resource}"`,
            { itemIndex },
          );
        }
      } catch (error) {
        if (error instanceof CastdApiError) {
          if (this.continueOnFail()) {
            returnData.push({
              json: {
                error: error.message,
                ...(error.statusCode !== undefined
                  ? { statusCode: error.statusCode }
                  : {}),
                ...(error.code !== undefined ? { code: error.code } : {}),
              },
              pairedItem: { item: itemIndex },
            });
            continue;
          }
          throw toNodeApiError(this.getNode(), error, itemIndex);
        }

        if (this.continueOnFail()) {
          returnData.push({
            json: {
              error: error instanceof Error ? error.message : String(error),
            },
            pairedItem: { item: itemIndex },
          });
          continue;
        }

        throw error instanceof NodeOperationError
          ? error
          : new NodeOperationError(
              this.getNode(),
              error instanceof Error ? error : String(error),
              { itemIndex },
            );
      }
    }

    return [returnData];
  }
}
