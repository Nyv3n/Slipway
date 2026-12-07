// Admin sign-in. The admin token is verified before it is kept and lives only in sessionStorage
// (cleared when the tab closes). No cookies are used, so there is no CSRF surface.

export interface TokenStore {
  get(): string | null;
  set(token: string): void;
  clear(): void;
}

const KEY = 'publisher.adminToken';

export function sessionTokenStore(storage: Storage = sessionStorage): TokenStore {
  return {
    get: () => storage.getItem(KEY),
    set: (t) => storage.setItem(KEY, t),
    clear: () => storage.removeItem(KEY),
  };
}

export function memoryTokenStore(): TokenStore {
  let value: string | null = null;
  return {
    get: () => value,
    set: (t) => {
      value = t;
    },
    clear: () => {
      value = null;
    },
  };
}

export interface Auth {
  signedIn(): boolean;
  token(): string | null;
  /** Explanation of the last automatic sign-out (e.g. token revoked); empty after a manual sign-out. */
  lastReason(): string;
  signIn(token: string): Promise<boolean>;
  signOut(): void;
  /** Sign out because the server rejected the token. */
  expire(reason: string): void;
  subscribe(fn: (signedIn: boolean) => void): () => void;
}

export function createAuth(store: TokenStore, verify: (token: string) => Promise<boolean>): Auth {
  const listeners = new Set<(s: boolean) => void>();
  let reason = '';
  const notify = () => listeners.forEach((fn) => fn(store.get() !== null));

  return {
    signedIn: () => store.get() !== null,
    token: () => store.get(),
    lastReason: () => reason,
    async signIn(raw) {
      const token = raw.trim();
      if (token === '') return false;
      if (!(await verify(token))) return false;
      store.set(token);
      reason = '';
      notify();
      return true;
    },
    signOut() {
      store.clear();
      reason = '';
      notify();
    },
    expire(why) {
      if (store.get() === null) return;
      store.clear();
      reason = why;
      notify();
    },
    subscribe(fn) {
      listeners.add(fn);
      fn(store.get() !== null);
      return () => listeners.delete(fn);
    },
  };
}
