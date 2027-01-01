import type { ReadSetting } from './read';

/** A setting of workers as GET /v1/settings lists it (schema/protocol/setting.schema.json). */
export type ReadListedSetting = ReadSetting & {
  /** Who set `lean_sessions` and when; absent when it is not set. */
  lean_sessions_set?: { by: string; at: string };
};
