// Copying text uses the async Clipboard API where available (secure contexts: localhost, https).
// It is missing on plain-http LAN addresses and may be refused by embedded or locked-down browsers,
// so fall back to a hidden textarea and execCommand('copy') in both cases.

export async function copyText(text: string, doc: Document = document): Promise<void> {
  if (globalThis.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Permission refused: try the legacy path below.
    }
  }
  legacyCopy(text, doc);
}

function legacyCopy(text: string, doc: Document): void {
  const ta = doc.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  ta.style.position = 'fixed';
  ta.style.opacity = '0';
  doc.body.appendChild(ta);
  ta.select();
  try {
    // Deprecated but still the only option where the Clipboard API is unavailable.
    if (!doc.execCommand('copy')) throw new Error('Copying is not allowed in this browser.');
  } finally {
    ta.remove();
  }
}

/** openHelper hands a publishermcp:// link to the clipboard helper registered with Windows. */
export function openHelper(link: string, win: Window = window): void {
  win.location.href = link;
}
