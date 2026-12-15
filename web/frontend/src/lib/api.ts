import type {
  ObjectsResponse,
  TimelineResponse,
  Health,
  AttributeChange,
  SDDiffResponse,
  FetchObjectsParams,
  FetchChangesParams,
  ADObject,
  VersionDetail,
  Feed,
} from './types';

const API_BASE = import.meta.env.VITE_API_BASE || '/api';

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public endpoint: string
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

async function handleResponse<T>(response: Response, endpoint: string): Promise<T> {
  if (!response.ok) {
    const message = response.status === 404
      ? 'Resource not found'
      : response.status >= 500
        ? 'Server error - please try again'
        : `Request failed (${response.status})`;
    throw new ApiError(message, response.status, endpoint);
  }
  try {
    return await response.json();
  } catch {
    throw new ApiError('Invalid response format', response.status, endpoint);
  }
}

export async function fetchObjects(params: FetchObjectsParams = {}): Promise<ObjectsResponse> {
  const { type = '', search = '', limit = 50, offset = 0 } = params;
  const urlParams = new URLSearchParams();
  if (type) urlParams.set('type', type);
  if (search) urlParams.set('search', search);
  urlParams.set('limit', limit.toString());
  urlParams.set('offset', offset.toString());

  const endpoint = `${API_BASE}/objects?${urlParams}`;
  const response = await fetch(endpoint);
  return handleResponse<ObjectsResponse>(response, endpoint);
}

export async function fetchObjectTimeline(id: string, limit = 50, offset = 0): Promise<TimelineResponse> {
  const endpoint = `${API_BASE}/objects/${id}/timeline?limit=${limit}&offset=${offset}`;
  const response = await fetch(endpoint);
  return handleResponse<TimelineResponse>(response, endpoint);
}

export async function fetchObject(id: string): Promise<ADObject> {
  const endpoint = `${API_BASE}/objects/${encodeURIComponent(id)}`;
  const response = await fetch(endpoint);
  return handleResponse<ADObject>(response, endpoint);
}

export async function fetchObjectByDN(dn: string): Promise<ADObject> {
  const endpoint = `${API_BASE}/objects/by-dn?dn=${encodeURIComponent(dn)}`;
  const response = await fetch(endpoint);
  return handleResponse<ADObject>(response, endpoint);
}

export async function fetchVersion(versionId: number): Promise<VersionDetail> {
  const endpoint = `${API_BASE}/versions/${versionId}`;
  const response = await fetch(endpoint);
  return handleResponse<VersionDetail>(response, endpoint);
}

export async function fetchChanges(params: FetchChangesParams = {}): Promise<Feed> {
  const urlParams = new URLSearchParams();
  if (params.attribute) urlParams.set('attribute', params.attribute);
  if (params.type) urlParams.set('type', params.type);
  if (params.changeType) urlParams.set('change_type', params.changeType);
  if (params.since) urlParams.set('since', params.since);
  if (params.until) urlParams.set('until', params.until);
  urlParams.set('limit', (params.limit ?? 50).toString());
  urlParams.set('offset', (params.offset ?? 0).toString());

  const endpoint = `${API_BASE}/changes?${urlParams}`;
  const response = await fetch(endpoint);
  return handleResponse<Feed>(response, endpoint);
}

export async function fetchChangedAttributes(): Promise<string[]> {
  const endpoint = `${API_BASE}/changed-attributes`;
  const response = await fetch(endpoint);
  return handleResponse<string[]>(response, endpoint);
}

export async function fetchHealth(): Promise<Health> {
  const endpoint = `${API_BASE}/health`;
  const response = await fetch(endpoint);
  return handleResponse<Health>(response, endpoint);
}

export async function fetchVersionChanges(versionId: number): Promise<AttributeChange[]> {
  const endpoint = `${API_BASE}/versions/${versionId}/changes`;
  const response = await fetch(endpoint);
  return handleResponse<AttributeChange[]>(response, endpoint);
}

export async function fetchSDDiff(oldValue: string, newValue: string): Promise<SDDiffResponse> {
  const endpoint = `${API_BASE}/sddiff`;
  const response = await fetch(endpoint, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ old_value: oldValue, new_value: newValue }),
  });
  return handleResponse<SDDiffResponse>(response, endpoint);
}

export async function fetchObjectTypes(): Promise<string[]> {
  const endpoint = `${API_BASE}/object-types`;
  const response = await fetch(endpoint);
  return handleResponse<string[]>(response, endpoint);
}
