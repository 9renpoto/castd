import type {
  IAuthenticateGeneric,
  ICredentialTestRequest,
  ICredentialType,
  INodeProperties,
} from "n8n-workflow";

export class CastdApi implements ICredentialType {
  name = "castdApi";
  displayName = "castd API";
  documentationUrl = "https://9renpoto.github.io/castd/";
  properties: INodeProperties[] = [
    {
      displayName: "Base URL",
      name: "baseUrl",
      type: "string",
      required: true,
      default: "",
      placeholder: "http://castd:8080",
      description:
        "Base URL of the castd management API without query strings or fragments.",
    },
    {
      displayName: "API Token",
      name: "apiToken",
      type: "string",
      typeOptions: {
        password: true,
      },
      required: true,
      default: "",
      description:
        "Bearer token configured via CASTD_API_TOKEN or CASTD_API_TOKEN_FILE.",
    },
  ];

  authenticate: IAuthenticateGeneric = {
    type: "generic",
    properties: {
      headers: {
        Authorization: "=Bearer {{$credentials.apiToken}}",
      },
    },
  };

  // Test against GET /api/episodes (not unauthenticated /healthz) so both
  // connectivity and Bearer token validity are verified.
  test: ICredentialTestRequest = {
    request: {
      baseURL: '={{$credentials.baseUrl.replace(/\\/+$/, "")}}',
      url: "/api/episodes",
      method: "GET",
    },
  };
}
