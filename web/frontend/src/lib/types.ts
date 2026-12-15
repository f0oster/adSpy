// API response types

export interface ADObject {
  id: string;
  dn: string;
  type: string;
  /** The directory partition the object lives in. */
  naming_context: string;
  updated_at: string;
  deleted_at?: string;
}

export interface ObjectsResponse {
  objects: ADObject[];
  total: number;
}

export type ChangeType = 'baseline' | 'created' | 'modified' | 'moved';

export interface TimelineEntry {
  version_id: number;
  usn_changed: number;
  change_type: ChangeType;
  /** When the poller saw this state. */
  observed_at: string;
  /** The object's whenChanged attribute at that point. */
  when_changed?: string;
  modified_by?: string;
  /**
   * Set when this version was recorded while catching up after a period
   * without polling. It may combine several changes.
   */
  gap?: PollGap;
}

export interface PollGap {
  started_at: string;
  ended_at: string;
}

export interface TimelineResponse {
  versions: TimelineEntry[];
  total: number;
  limit: number;
  offset: number;
}

export interface Health {
  status: 'ok' | 'stale' | 'unknown';
  domain_name?: string;
  domain_controller?: string;
  last_poll_at?: string;
  last_success_at?: string;
  processed_usn: number;
  highest_usn: number;
  lag: number;
  recent_failures: number;
  stale_after_seconds: number;
}

/**
 * One attribute that differs between a version and the one before.
 * Single-valued attributes carry old_value and new_value; multi-valued
 * attributes carry the values added and removed.
 */
export interface AttributeChange {
  attribute: string;
  is_single_valued: boolean;
  old_value?: string[] | null;
  new_value?: string[] | null;
  added?: string[] | null;
  removed?: string[] | null;
}

export interface SIDInfo {
  raw: string;
  resolved_name?: string;
}

export interface ACE {
  type_name?: string;
  type_code?: number;
  flags?: string[];
  sid?: SIDInfo;
  mask?: number;
  mask_flags?: string[];
  object_type_guid?: string;
  inherited_object_type_guid?: string;
}

export type ACEStatusType = 'added' | 'removed' | 'moved' | 'unchanged';

export interface ACEState {
  position: number;
  status: ACEStatusType;
  ace?: ACE;
  moved_to?: number;
  moved_from?: number;
}

export interface ACLDiff {
  old_aces?: ACEState[];
  new_aces?: ACEState[];
}

export interface SDDiffResponse {
  has_changes: boolean;
  owner_changed?: boolean;
  group_changed?: boolean;
  control_flags_changed?: boolean;
  old_owner?: SIDInfo;
  new_owner?: SIDInfo;
  old_group?: SIDInfo;
  new_group?: SIDInfo;
  old_control_flags?: number;
  new_control_flags?: number;
  dacl_diff?: ACLDiff;
}

export interface FetchObjectsParams {
  type?: string;
  search?: string;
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
