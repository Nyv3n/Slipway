/** Defaults of the device approval form (C23): the project the script named, if the person maintains
 * it (else their only one), the access the script asked for and the usual token lifetime. */
export function deviceDefaults(hints: Record<string, unknown>, maintained: string[]): Record<string, unknown> {
  const named = typeof hints.project === 'string' ? hints.project : '';
  const project = maintained.includes(named) ? named : maintained.length === 1 ? maintained[0] : '';
  const scope = typeof hints.scope === 'string' ? hints.scope.split(' ') : [];
  return { project, access: scope.includes('publish') ? 'publish' : 'read', days: 90 };
}
