// Names of Slipway's routes for the phone header and the document title.
import { pageTitle, type Route } from '@webmcp-kit/ui/lib/router';

const TITLES: Record<string, string> = {
  projects: 'Projects',
  guide: 'Changelog guide',
  listeners: 'Listeners',
  settings: 'Settings',
  trash: 'Trash',
  audit: 'Audit log',
  people: 'People',
  account: 'Account',
  authorize: 'Connect an agent',
  device: 'Sign in a script',
  'not-found': 'Page not found',
};

/** routeLabel names a route for the header on phones and the document title. */
export function routeLabel(route: Route): string {
  if (route.name === 'project') return route.params.project ?? '';
  if (route.name === 'version') return `${route.params.project ?? ''} ${route.params.version ?? ''}`;
  return TITLES[route.name] ?? '';
}

/** routeTitle is the document title of a route ("my-plugin 1.2.0 · Slipway"). */
export function routeTitle(route: Route): string {
  return pageTitle(routeLabel(route), 'Slipway');
}
