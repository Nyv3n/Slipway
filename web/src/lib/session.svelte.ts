// App-wide session: the website signs in through the identity provider (the server sets an HttpOnly
// session cookie), so the page never sees a credential. GET /me answers the kit's account and CSRF
// token plus Slipway's project roles (the kit's session store keeps no app fields, so Slipway reads
// /me here). A 401 from any request means the session ended.
import { ApiError, createClient } from '@webmcp-kit/ui/lib/api';
import { type Me, type MeResponse, meFrom } from './account';

const state = $state<{ me: Me | null; csrf: string | null; loading: boolean; reason: string }>({
  me: null,
  csrf: null,
  loading: true,
  reason: '',
});

export const api = createClient({
  onUnauthorized: (reason) => {
    if (state.me !== null) state.reason = reason;
    state.me = null;
    state.csrf = null;
  },
  // Unsafe cookie requests carry the session's CSRF token from GET /me.
  csrf: () => state.csrf,
});

/** load asks the server who is signed in; without a session the sign-in screen is shown. */
export async function loadSession(): Promise<void> {
  state.loading = true;
  try {
    const res = await api.get<MeResponse>('/me');
    state.me = meFrom(res);
    state.csrf = res.csrf_token;
  } catch (e) {
    state.me = null;
    state.csrf = null;
    if (!(e instanceof ApiError && e.status === 401)) state.reason = e instanceof Error ? e.message : String(e);
  } finally {
    state.loading = false;
  }
}

/** signOut ends the session on the server (an unsafe request: it carries the CSRF token), then shows
 * the sign-in screen. */
export async function signOut(): Promise<void> {
  try {
    await fetch('/auth/logout', {
      method: 'POST',
      credentials: 'same-origin',
      headers: state.csrf ? { 'X-CSRF-Token': state.csrf } : {},
    });
  } finally {
    state.me = null;
    state.csrf = null;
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
