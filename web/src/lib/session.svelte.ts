// App-wide session: the website signs in through the identity provider (the server sets an HttpOnly
// session cookie), so the page never sees a token. A 401 from any request means the session ended.
import { ApiError, createClient } from '@webmcp-kit/ui/lib/api';
import { type Me, signInURL } from './account';

const state = $state<{ me: Me | null; loading: boolean; reason: string }>({ me: null, loading: true, reason: '' });

export const api = createClient({
  onUnauthorized: (reason) => {
    if (state.me !== null) state.reason = reason;
    state.me = null;
  },
  // Cookie requests carry no CSRF token until the server issues one with GET /me.
  csrf: () => null,
});

/** load asks the server who is signed in; without a session the sign-in screen is shown. */
export async function loadSession(): Promise<void> {
  state.loading = true;
  try {
    state.me = await api.get<Me>('/me');
  } catch (e) {
    state.me = null;
    if (!(e instanceof ApiError && e.status === 401)) state.reason = e instanceof Error ? e.message : String(e);
  } finally {
    state.loading = false;
  }
}

/** signIn leaves for the identity provider and returns to the current page. */
export function signIn(): void {
  window.location.assign(signInURL(window.location.hash));
}

/** signOut ends the session on the server, then shows the sign-in screen. */
export async function signOut(): Promise<void> {
  try {
    await fetch('/auth/logout', { method: 'POST', credentials: 'same-origin' });
  } finally {
    state.me = null;
    state.reason = '';
  }
}

export const session = {
  get me(): Me | null {
    return state.me;
  },
  get signedIn(): boolean {
    return state.me !== null;
  },
  get admin(): boolean {
    return state.me?.admin ?? false;
  },
  get loading(): boolean {
    return state.loading;
  },
  /** Why the session ended or could not be loaded (empty after a manual sign-out). */
  get reason(): string {
    return state.reason;
  },
};
