// The API types are generated from the Go structs the server sends; see
// api-types.gen.ts. This file gives some of them the names the components
// use and adds the types that exist only in the frontend.

export type {
  ADObject,
  ObjectList as ObjectsResponse,
  Version as TimelineEntry,
  Timeline as TimelineResponse,
  PollGap,
  AttributeChange,
  SnapshotAttribute,
  VersionDetail,
  Feed,
  FeedItem,
  Health,
  ChangeType,
  SDDiff as SDDiffResponse,
  SIDInfo,
  ACEInfoDTO as ACE,
  ACEStateDTO as ACEState,
  ACLDiffDTO as ACLDiff,
  ACEStatusType,
} from './api-types.gen';

export interface FetchObjectsParams {
  type?: string;
  search?: string;
  limit?: number;
  offset?: number;
}

export interface FetchChangesParams {
  attribute?: string;
  type?: string;
  changeType?: string;
  /** RFC 3339 times. */
  since?: string;
  until?: string;
  limit?: number;
  offset?: number;
}

// Shared component types
export interface ChangeCounts {
  added: number;
  removed: number;
  moved: number;
  unchanged: number;
}
