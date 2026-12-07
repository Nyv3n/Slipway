// App-wide sign-in state and API client, wired together: a 401 from any request signs out.
import { ApiError, createClient } from './api/client';
import { createAuth, sessionTokenStore } from './auth';

type WhoAmI = { actor: string; project?: string };

// Verifies a candidate admin token before it is kept: it must authenticate as the admin.
async function verifyAdmin(token: string): Promise<boolean> {
  const probe = createClient({ getToken: () => token, onUnauthorized: () => {} });
  try {
    const me = await probe.get<WhoAmI>('/whoami');
    return me.actor === 'admin';
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) return false;
    throw e;
  }
}

export const auth = createAuth(sessionTokenStore(), verifyAdmin);

export const api = createClient({
  getToken: () => auth.token(),
  onUnauthorized: (reason) => auth.expire(reason),
});

const state = $state({ signedIn: auth.signedIn(), reason: '' });
auth.subscribe((signedIn) => {
  state.signedIn = signedIn;
  state.reason = auth.lastReason();
});

export const session = {
  get signedIn(): boolean {
    return state.signedIn;
  },
  /** Why the user was signed out automatically (empty after a manual sign-out). */
  get reason(): string {
    return state.reason;
  },
};
