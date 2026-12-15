// A small hash-based router, so that every object and version has a URL
// that can be bookmarked and shared.
//
//   #/changes?attribute=member&...     the change feed (also the start page),
//                                      with its filters in the query
//   #/objects?search=...&type=...      the list of objects, with its filters
//   #/objects/{id}                     an object's history, newest version shown
//   #/objects/{id}/versions/{version}  the history with that version shown
//   #/dn/{distinguished name}          looks the object up, then goes to it
//   #/failures                         objects the poller could not record

export type Route =
  | { name: 'changes'; query: Record<string, string> }
  | { name: 'objects'; query: Record<string, string> }
  | { name: 'object'; objectId: string }
  | { name: 'version'; objectId: string; versionId: number }
  | { name: 'dn'; dn: string }
  | { name: 'failures' }
  | { name: 'not-found' };

export function parseRoute(hash: string): Route {
  const [path, queryString = ''] = hash.replace(/^#\/?/, '').split('?', 2);
  const parts = path.split('/').filter(Boolean).map(decodeURIComponent);

  if (parts.length === 0 || (parts.length === 1 && parts[0] === 'changes')) {
    return { name: 'changes', query: Object.fromEntries(new URLSearchParams(queryString)) };
  }
  if (parts.length === 1 && parts[0] === 'objects') {
    return { name: 'objects', query: Object.fromEntries(new URLSearchParams(queryString)) };
  }
  if (parts[0] === 'objects' && parts.length === 2) {
    return { name: 'object', objectId: parts[1] };
  }
  if (parts[0] === 'objects' && parts.length === 4 && parts[2] === 'versions') {
    const versionId = Number(parts[3]);
    if (Number.isInteger(versionId) && versionId > 0) {
      return { name: 'version', objectId: parts[1], versionId };
    }
  }
  if (parts.length === 1 && parts[0] === 'failures') {
    return { name: 'failures' };
  }
  if (parts[0] === 'dn' && parts.length === 2) {
    return { name: 'dn', dn: parts[1] };
  }
  return { name: 'not-found' };
}

export const links = {
  changes: (query: Record<string, string> = {}) => {
    const params = new URLSearchParams(Object.entries(query).filter(([, value]) => value !== ''));
    const queryString = params.toString();
    return queryString ? `#/changes?${queryString}` : '#/changes';
  },
  objects: (query: Record<string, string> = {}) => {
    const params = new URLSearchParams(Object.entries(query).filter(([, value]) => value !== ''));
    const queryString = params.toString();
    return queryString ? `#/objects?${queryString}` : '#/objects';
  },
  object: (objectId: string) => `#/objects/${encodeURIComponent(objectId)}`,
  version: (objectId: string, versionId: number) =>
    `#/objects/${encodeURIComponent(objectId)}/versions/${versionId}`,
  dn: (dn: string) => `#/dn/${encodeURIComponent(dn)}`,
  failures: () => '#/failures',
};

class Router {
  current: Route = $state(parseRoute(window.location.hash));

  constructor() {
    window.addEventListener('hashchange', () => {
      this.current = parseRoute(window.location.hash);
    });
  }

  go(href: string) {
    window.location.hash = href;
  }

  /** Goes to href without leaving the current page in the history. */
  replace(href: string) {
    window.location.replace(href);
  }
}

export const router = new Router();
