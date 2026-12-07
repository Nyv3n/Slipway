<script lang="ts">
  import { ApiError } from '../lib/api/client';
  import { auth } from '../lib/session.svelte';

  let { onclose }: { onclose: () => void } = $props();

  let dialog: HTMLDialogElement;
  let token = $state('');
  let busy = $state(false);
  let error = $state('');

  $effect(() => {
    dialog.showModal();
  });

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      if (await auth.signIn(token)) {
        token = '';
        dialog.close();
      } else {
        error = token.trim() === '' ? 'Enter the admin token.' : 'That is not a valid admin token.';
      }
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Could not reach the server.';
    } finally {
      busy = false;
    }
  }
</script>

<dialog bind:this={dialog} {onclose} aria-labelledby="signin-title">
  <form onsubmit={submit}>
    <h2 id="signin-title">Admin sign-in</h2>
    <p class="hint">
      The admin token is printed in the server log on first start and stored in
      <code>/data/admin-token.txt</code>. It is kept only for this browser tab.
    </p>
    <label>
      Admin token
      <input
        type="password"
        bind:value={token}
        autocomplete="off"
        spellcheck="false"
        required
        disabled={busy}
      />
    </label>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="actions">
      <button type="button" onclick={() => dialog.close()} disabled={busy}>Cancel</button>
      <button type="submit" disabled={busy}>{busy ? 'Checking…' : 'Sign in'}</button>
    </div>
  </form>
</dialog>

<style>
  dialog {
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 1.25rem;
    width: min(28rem, 90vw);
    background: var(--bg);
    color: var(--fg);
  }
  dialog::backdrop {
    background: rgb(0 0 0 / 0.4);
  }
  h2 {
    margin: 0 0 0.5rem;
    font-size: 1.1rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
    margin: 0.75rem 0;
  }
  input {
    font: inherit;
    padding: 0.4rem 0.5rem;
  }
  .hint {
    color: var(--muted);
    font-size: 0.9rem;
  }
  .error {
    color: var(--danger);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
  }
</style>
