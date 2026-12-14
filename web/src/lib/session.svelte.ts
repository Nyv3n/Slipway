// App-wide session: the website signs in through the identity provider (the server sets an HttpOnly
// session cookie), so the page never sees a credential. The kit's session holds the account and CSRF token
// (its signOut() in the account menu needs both); Slipway reads its project roles from the same GET /me
// answer. A 401 from any request means the session ended.
import { ApiError, createClient, errorText, type ApiClient } from '@webmcp-kit/ui/lib/api';
import {
  clearSession,
  loadSession as loadKitSession,
  session as kitSession,
} from '@webmcp-kit/ui/lib/session.svelte';
import { type Me, type MeResponse, meFrom } from './account';

const state = $state<{ me: Me | null; loading: boolean; reason: string }>({
  me: null,
  loading: true,
  reason: '',
});

export const api = createClient({
  onUnauthorized: (reason) => {
    if (kitSession.account !== null) state.reason = reason;
    state.me = null;
    clearSession();
  },
  // Unsafe cookie requests carry the session's CSRF token from GET /me.
  csrf: () => kitSession.csrfToken,
});

/** loadSession asks the server who is signed in (one GET /me, shared with the kit session); without a
 * session the sign-in screen is shown. */
export async function loadSession(): Promise<void> {
  state.loading = true;
  let answer: MeResponse | null = null;
  const reader: ApiClient = {
    ...api,
    get: async <T>(path: string): Promise<T> => {
      answer = await api.get<MeResponse>(path);
      return answer as T;
    },
  };
  try {
    await loadKitSession(reader);
    state.me = answer && kitSession.account ? meFrom(answer) : null;
    if (kitSession.error) state.reason = kitSession.error;
  } catch (e) {
    state.me = null;
    if (!(e instanceof ApiError && e.status === 401)) state.reason = errorText(e);
  } finally {
    state.loading = false;
  }
}

export const session = {
  /** The signed-in person with their project roles; null once the kit session forgot them (sign-out). */
  get me(): Me | null {
    return kitSession.account ? state.me : null;
  },
  get signedIn(): boolean {
    return this.me !== null;
  },
  get admin(): boolean {
    return this.me?.admin ?? false;
  },
  get loading(): boolean {
    return state.loading;
  },
  /** Why the session ended or could not be loaded (empty after a manual sign-out). */
  get reason(): string {
    return state.reason;
  },
};
