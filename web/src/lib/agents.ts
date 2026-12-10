// Agent authorization (FR-096, FR-097): consent request and approved agents (pure; unit-tested).

export interface ConsentRequest {
  client_name: string;
  redirect_host: string;
  scope: string;
  /** A problem with the request; it can only be returned to the agent, not approved. */
  error?: string;
}

export interface AgentView {
  id: number;
  client_name: string;
  client_id: string;
  approved_by: string;
  /** Email of the person the agent acts for. */
  owner: string;
  /** read or publish. */
  scope: string;
  created_at: string;
  last_used_at: string;
}

/** consentQuery extracts the authorization request query from a "#/authorize?..." hash. */
export function consentQuery(hash: string): string {
  const i = hash.indexOf('?');
  return i < 0 ? '' : hash.slice(i + 1);
}

/** isLocalRedirect reports whether the agent's callback is on this computer. */
export function isLocalRedirect(host: string): boolean {
  const name = host.replace(/:\d+$/, '').replace(/^\[|\]$/g, '');
  return name === 'localhost' || name === '::1' || /^127\./.test(name);
}
