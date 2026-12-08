// Copying text works in secure contexts (localhost, https) via the async Clipboard API. On a plain
// http LAN address that API is unavailable, so fall back to a hidden textarea and execCommand.

export async function copyText(text: string, doc: Document = document): Promise<void> {
  if (globalThis.isSecureContext && navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const ta = doc.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  ta.style.position = 'fixed';
  ta.style.opacity = '0';
  doc.body.appendChild(ta);
  ta.select();
  try {
    // Deprecated but still the only option outside secure contexts.
    if (!doc.execCommand('copy')) throw new Error('Copying is not allowed in this browser.');
  } finally {
    ta.remove();
  }
}
