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
  NamingContext,
  PollFailure,
  ObjectSummary,
  ChangeType,
  SDDiff as SDDiffResponse,
  SDView,
  SIDInfo,
  ACEInfoDTO as ACE,
  ACEStateDTO as ACEState,
  ACLDiffDTO as ACLDiff,
  ACEStatusType,
} from './api-types.gen';

export interface FetchObjectsParams {
  type?: string;
  search?: string;
  namingContext?: string;
  limit?: number;
  offset?: number;
}

export interface FetchChangesParams {
  /** Part of the object's name or distinguished name. */
  search?: string;
  attribute?: string;
  type?: string;
  changeType?: string;
  /** RFC 3339 times. */
  since?: string;
  until?: string;
  /** Only changes older than this version. */
  before?: number;
  limit?: number;
  offset?: number;
}
