// Theme choice: follows the operating system unless the person picks light or dark. The choice is a
// UI preference, so it may live in localStorage (nothing secret is ever stored there).

export type Theme = 'system' | 'light' | 'dark';
const KEY = 'publishermcp.theme';

/** parseTheme accepts only the three known values; anything else means "system". */
export function parseTheme(raw: string | null | undefined): Theme {
  return raw === 'light' || raw === 'dark' ? raw : 'system';
}

function read(): Theme {
  try {
    return parseTheme(localStorage.getItem(KEY));
  } catch {
    return 'system';
  }
}

function apply(t: Theme): void {
  const root = document.documentElement;
  if (t === 'system') root.removeAttribute('data-theme');
  else root.setAttribute('data-theme', t);
}

const state = $state<{ theme: Theme }>({ theme: read() });
apply(state.theme);

export function setTheme(t: Theme): void {
  state.theme = t;
  apply(t);
  try {
    if (t === 'system') localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, t);
  } catch {
    // Storage may be unavailable (private mode); the choice then lasts for this page only.
  }
}

export const theme = {
  get current(): Theme {
    return state.theme;
  },
};
