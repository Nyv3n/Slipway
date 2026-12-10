// Typed REST client. The website uses only the public REST API (constitution Principle IV).

export interface Problem {
  type?: string;
  title?: string;
  status?: number;
  detail?: string;
  field?: string;
  rule?: string;
  value?: string;
  suggestion?: string;
  docs?: string;
  request_id?: string;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly problem: Problem | null,
    message: string,
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

export interface ClientOptions {
  fetch?: typeof fetch;
  base?: string;
  /** Called with the server's explanation when a request is rejected with 401. */
  onUnauthorized: (reason: string) => void;
}

export interface Client {
  get<T>(path: string): Promise<T>;
  post<T>(path: string, body?: unknown): Promise<T>;
  put<T>(path: string, body?: unknown): Promise<T>;
  patch<T>(path: string, body?: unknown): Promise<T>;
  del<T>(path: string): Promise<T>;
}

export function createClient(opts: ClientOptions): Client {
  const fetchFn = opts.fetch ?? fetch.bind(globalThis);
  const base = opts.base ?? '/api/v1';

  async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers = new Headers({ Accept: 'application/json' });
    // The session cookie (HttpOnly, SameSite=Lax) authenticates; the server rejects cross-origin
    // unsafe requests, so no CSRF token is needed.
    const init: RequestInit = { method, headers, credentials: 'same-origin' };
    if (body !== undefined) {
      headers.set('Content-Type', 'application/json');
      init.body = JSON.stringify(body);
    }

    let res: Response;
    try {
      res = await fetchFn(base + path, init);
    } catch (e) {
      throw new ApiError(0, null, `Network error: ${(e as Error).message}`);
    }

    const type = res.headers.get('Content-Type') ?? '';
    const isJSON = type.includes('json');
    if (!res.ok) {
      const problem: Problem | null = isJSON ? ((await res.json().catch(() => null)) as Problem | null) : null;
      const message = problem?.detail ?? problem?.title ?? `HTTP ${res.status}`;
      if (res.status === 401) opts.onUnauthorized(message);
      throw new ApiError(res.status, problem, message);
    }
    if (res.status === 204 || !isJSON) return undefined as T;
    return (await res.json()) as T;
  }

  return {
    get: (p) => request('GET', p),
    post: (p, b) => request('POST', p, b),
    put: (p, b) => request('PUT', p, b),
    patch: (p, b) => request('PATCH', p, b),
    del: (p) => request('DELETE', p),
  };
}
