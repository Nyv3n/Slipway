// Toasts: the one consistent place for results that have no control to sit next to
// (design-guide.md section 8). Confirmations leave after four seconds; errors stay until dismissed.

export interface Toast {
  id: number;
  kind: 'success' | 'error';
  text: string;
}

const state = $state<{ items: Toast[] }>({ items: [] });
let next = 1;

export function dismiss(id: number): void {
  state.items = state.items.filter((t) => t.id !== id);
}

/** toast shows a short confirmation ("Saved.") or, with kind "error", a message that stays. */
export function toast(text: string, kind: Toast['kind'] = 'success'): void {
  const id = next++;
  state.items = [...state.items, { id, kind, text }];
  if (kind === 'success') setTimeout(() => dismiss(id), 4000);
}

export const toasts = {
  get items(): readonly Toast[] {
    return state.items;
  },
};
