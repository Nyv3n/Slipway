// The Windows clipboard helper (slipway-clip) registers the slipway:// scheme.

/** openHelper hands a slipway:// link to the clipboard helper registered with Windows. */
export function openHelper(link: string, win: Window = window): void {
  win.location.href = link;
}
