// Reactive view of the current hash route. Matching comes from the kit router.
import { matchRoute, routeQuery, type Route, type RouteDef } from '@webmcp-kit/ui/lib/router';

export const routes: readonly RouteDef[] = [
  { name: 'projects', pattern: '/' },
  { name: 'project', pattern: '/projects/:project' },
  { name: 'version', pattern: '/projects/:project/versions/:version' },
  { name: 'guide', pattern: '/guide' },
  { name: 'listeners', pattern: '/listeners' },
  { name: 'settings', pattern: '/settings' },
  { name: 'trash', pattern: '/trash' },
  { name: 'audit', pattern: '/audit' },
  { name: 'people', pattern: '/people' },
  { name: 'account', pattern: '/account' },
  { name: 'authorize', pattern: '/authorize' }, // OAuth consent (query after '?')
  { name: 'device', pattern: '/device' }, // device approval for scripts (?code=)
];

const state = $state<{ route: Route; query: URLSearchParams }>({
  route: matchRoute(routes, location.hash),
  query: routeQuery(location.hash),
});

window.addEventListener('hashchange', () => {
  state.route = matchRoute(routes, location.hash);
  state.query = routeQuery(location.hash);
});

export const current = {
  get route(): Route {
    return state.route;
  },
  /** Query parameters after '?' in the hash, e.g. the selected tab of a project. */
  get query(): URLSearchParams {
    return state.query;
  },
};
