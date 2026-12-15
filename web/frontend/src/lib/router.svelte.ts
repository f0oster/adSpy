// A small hash-based router, so that every object and version has a URL
// that can be bookmarked and shared.
//
//   #/changes                          the change feed (also the start page)
//   #/objects/{id}                     an object's timeline
//   #/objects/{id}/versions/{version}  one version of an object
//   #/dn/{distinguished name}          looks the object up, then goes to it

export type Route =
  | { name: 'changes' }
  | { name: 'object'; objectId: string }
  | { name: 'version'; objectId: string; versionId: number }
  | { name: 'dn'; dn: string }
  | { name: 'not-found' };

export function parseRoute(hash: string): Route {
  const parts = hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent);

  if (parts.length === 0 || (parts.length === 1 && parts[0] === 'changes')) {
    return { name: 'changes' };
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
  if (parts[0] === 'dn' && parts.length === 2) {
    return { name: 'dn', dn: parts[1] };
  }
  return { name: 'not-found' };
}

export const links = {
  changes: () => '#/changes',
  object: (objectId: string) => `#/objects/${encodeURIComponent(objectId)}`,
  version: (objectId: string, versionId: number) =>
    `#/objects/${encodeURIComponent(objectId)}/versions/${versionId}`,
  dn: (dn: string) => `#/dn/${encodeURIComponent(dn)}`,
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
