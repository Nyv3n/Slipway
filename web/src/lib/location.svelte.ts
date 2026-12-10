// Reactive view of the current hash route. Pure matching lives in router.ts (unit-tested).
import { matchRoute, type Route, type RouteDef } from './router';

export const routes: readonly RouteDef[] = [
  { name: 'projects', pattern: '/' },
  { name: 'project', pattern: '/projects/:project' },
  { name: 'version', pattern: '/projects/:project/versions/:version' },
  { name: 'guide', pattern: '/guide' },
  { name: 'listeners', pattern: '/listeners' },
  { name: 'settings', pattern: '/settings' },
  { name: 'trash', pattern: '/trash' },
  { name: 'audit', pattern: '/audit' },
  { name: 'users', pattern: '/users' },
  { name: 'account', pattern: '/account' },
  { name: 'authorize', pattern: '/authorize' }, // OAuth consent (query after '?')
];

const state = $state<{ route: Route }>({ route: matchRoute(routes, location.hash) });

window.addEventListener('hashchange', () => {
  state.route = matchRoute(routes, location.hash);
});

export const current = {
  get route(): Route {
    return state.route;
  },
};
