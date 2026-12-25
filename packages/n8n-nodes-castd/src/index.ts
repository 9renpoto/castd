export const PACKAGE_NAME = "n8n-nodes-castd";

export {
  CastdApiError,
  type CastdApiErrorOptions,
  parseCastdError,
} from "./client/errors";
export {
  buildEpisodeUpsertMultipart,
  type EpisodeUpsertMultipartInput,
  type MultipartPayload,
} from "./client/multipart";
export {
  type AudioBinaryInput,
  EPISODE_ID_PATTERN,
  MAX_DESCRIPTION_CHARS,
  MAX_LINK_CHARS,
  MAX_TITLE_CHARS,
  normalizeBaseUrl,
  type ValidatedAudioBinary,
  validateAudioBinary,
  validateEpisodeId,
} from "./client/validation";
export { CastdApi } from "./credentials/CastdApi.credentials";
export { Castd } from "./nodes/Castd/Castd.node";
