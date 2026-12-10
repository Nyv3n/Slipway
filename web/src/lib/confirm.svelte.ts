// Confirmations (design-guide.md section 8, Dialog): one dialog that names the object and the
// consequence. Screens call confirmAction(); ConfirmHost in the app shell renders the request.
import type { IconName } from '../ui/icons';

export interface ConfirmRequest {
  /** Dialog title, e.g. "Delete project". */
  title: string;
  /** The question; "{}" marks where the object's name goes, e.g. "Delete {}?". */
  question: string;
  /** The object the action applies to; shown emphasised. */
  object: string;
  /** What happens, e.g. "Servers using it lose access immediately." */
  consequence?: string;
  /** danger: irreversible or destructive; warning: reversible but disruptive. */
  severity?: 'danger' | 'warning' | 'none';
  /** Label and icon of the confirming button. */
  confirm: string;
  icon: IconName;
}

interface Pending extends ConfirmRequest {
  resolve: (ok: boolean) => void;
}

const state = $state<{ pending: Pending | null }>({ pending: null });

/** confirmAction asks the person and resolves to true only when they confirm. */
export function confirmAction(request: ConfirmRequest): Promise<boolean> {
  state.pending?.resolve(false);
  return new Promise((resolve) => {
    state.pending = { ...request, resolve };
  });
}

/** answer closes the open confirmation. */
export function answer(ok: boolean): void {
  const p = state.pending;
  state.pending = null;
  p?.resolve(ok);
}

export const confirmation = {
  get pending(): ConfirmRequest | null {
    return state.pending;
  },
};

/** questionParts splits a question at "{}" so the object can be emphasised. */
export function questionParts(question: string): [string, string] {
  const i = question.indexOf('{}');
  return i < 0 ? [question + ' ', ''] : [question.slice(0, i), question.slice(i + 2)];
}
