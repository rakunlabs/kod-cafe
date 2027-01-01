<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';
  import { load as reload } from '@/lib/state.svelte';

  type Settings = { enabled: boolean; provider: string; from: string; from_name: string; host: string; port: number; security: string; username: string; password: string; url: string; key: string };
  type Answer = { settings: Settings; has_password: boolean; has_key: boolean; failed: { time: string; why: string } | null };
  const ports: Record<string, number> = { starttls: 587, tls: 465, none: 25 };

  let answer = $state<Answer | null>(null);
  let error = $state('');
  let notice = $state('');
  let testError = $state('');
  let testNotice = $state('');
  let to = $state('');
  let busy = $state(false);

  async function load() {
    try {
      answer = await web<Answer>('GET', '/admin/mail');
    } catch (e) {
      error = said(e);
    }
  }
  onMount(load);

  async function save(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = notice = '';
    try {
      await web('PUT', '/admin/mail', { ...answer!.settings, port: Number(answer!.settings.port) });
      notice = 'Saved.';
      await Promise.all([load(), reload()]);
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
  async function test(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    testError = testNotice = '';
    try {
      await web('POST', '/admin/mail/test', { email: to });
      testNotice = `The mail to ${to} is on its way.`;
    } catch (e) {
      testError = said(e);
    } finally {
      busy = false;
    }
  }
</script>

<Page title="Mail" text="With mail, new accounts need an address that works, and people can choose a new password if they forgot theirs.">
  {#if error && !answer}<Notice>{error}</Notice>{/if}
  {#if answer}
    {@const settings = answer.settings}
    <div class="max-w-md space-y-12">
      {#if answer.failed}<Notice>The last mail didn't get out, at {new Date(answer.failed.time).toLocaleString('en')}: {answer.failed.why}</Notice>{/if}
      <form class="space-y-4" onsubmit={save}>
        <label class="check"><input type="checkbox" bind:checked={settings.enabled} /><span>Send mails</span></label>
        <div>
          <label class="mb-1 block text-sm font-medium" for="provider">Send with</label>
          <select id="provider" class="input" bind:value={settings.provider}><option value="nightmail">Nightmail</option><option value="smtp">An SMTP server</option></select>
        </div>
        <Field label="Sender" type="email" bind:value={settings.from} required placeholder="hello@example.com" autocomplete="off" />
        <Field label="Name of the sender" bind:value={settings.from_name} autocomplete="off" />
        {#if settings.provider === 'nightmail'}
          <Field label="API key" type="password" bind:value={settings.key} required={!answer.has_key} autocomplete="new-password" hint="{answer.has_key ? 'Empty to keep the one that is saved. ' : ''}One that can only send is enough. The domain of the sender has to be verified there." />
          <Field label="Address of Nightmail" type="url" bind:value={settings.url} required autocomplete="off" hint="Only another one for your own installation." />
        {:else}
          <Field label="Server" bind:value={settings.host} required placeholder="smtp.example.com" autocomplete="off" spellcheck="false" />
          <div class="grid grid-cols-[1fr_7rem] gap-3">
            <div>
              <label class="mb-1 block text-sm font-medium" for="security">Encryption</label>
              <select id="security" class="input" bind:value={settings.security} onchange={() => Object.values(ports).includes(Number(settings.port)) && (settings.port = ports[settings.security])}><option value="starttls">STARTTLS</option><option value="tls">TLS</option><option value="none">None</option></select>
            </div>
            <Field label="Port" type="number" min={1} max={65535} bind:value={settings.port} required />
          </div>
          <Field label="Username" bind:value={settings.username} autocomplete="off" spellcheck="false" hint="Empty if the server needs none." />
          <Field label="Password" type="password" bind:value={settings.password} autocomplete="new-password" hint={answer.has_password ? 'Empty to keep the one that is saved.' : undefined} />
        {/if}
        {#if error}<Notice>{error}</Notice>{/if}
        {#if notice}<Notice kind="ok">{notice}</Notice>{/if}
        <button class="btn btn-main" disabled={busy}>Save</button>
      </form>
      <section aria-labelledby="test">
        <h2 id="test" class="text-lg">Test</h2>
        <form class="mt-3 space-y-4" onsubmit={test}>
          <Field label="Send a mail to" type="email" bind:value={to} required autocomplete="email" hint="With what is saved, also while mails are off." />
          {#if testError}<Notice>{testError}</Notice>{/if}
          {#if testNotice}<Notice kind="ok">{testNotice}</Notice>{/if}
          <button class="btn" disabled={busy}>Send test</button>
        </form>
      </section>
    </div>
  {/if}
</Page>
