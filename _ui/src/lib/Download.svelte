<script lang="ts">
  import { onMount } from 'svelte';
  import { web } from '@/lib/api';
  import { day, size } from '@/lib/format';

  type File = { system: string; url: string; size: number };
  type Release = { version: string; date: string; files: File[] };
  const code = 'https://github.com/rakunlabs/kod';
  const names: Record<string, string> = {
    'linux-x86_64': 'Linux, x86-64',
    'linux-arm64': 'Linux, arm64',
    'macos-arm64': 'macOS, Apple silicon',
    'macos-x86_64': 'macOS, Intel',
    'windows-x86_64': 'Windows, x86-64',
  };
  const script = 'curl -fsSL https://raw.githubusercontent.com/rakunlabs/kod/main/install.sh | sh';

  let release = $state<Release | null>(null);
  let copied = $state(false);
  const agent = navigator.userAgent;
  const phone = /Android|iPhone|iPad|Mobile/.test(agent);
  const windows = !phone && /Windows/.test(agent);
  const own = $derived(windows ? release?.files.find((file) => file.system === 'windows-x86_64') : undefined);
  const files = $derived(Object.keys(names).flatMap((system) => release?.files.find((file) => file.system === system) ?? []));

  onMount(() => void web<{ release: Release | null }>('GET', '/kod').then((answer) => (release = answer.release), () => {}));

  async function copy() {
    await navigator.clipboard.writeText(script);
    copied = true;
    setTimeout(() => (copied = false), 2000);
  }
</script>

{#if release && files.length}
  <p class="mt-4 max-w-[62ch] text-muted">Version {release.version}, from {day(release.date)}. kod is at an early stage, so expect things to change. <a class="link" href="{code}/blob/main/CHANGELOG.md">What is new</a></p>
  {#if phone}
    <p class="mt-5 max-w-[62ch]">kod runs on Linux, macOS and Windows. Open this page there.</p>
  {:else if own}
    <a class="btn btn-main mt-5" href={own.url}>Download for Windows</a>
    <p class="mt-3 max-w-[62ch] text-sm text-muted">Unpack the file and start <code class="font-mono">kod.exe</code>. It is not signed, so Windows asks at the first start: choose “More info” and “Run anyway”. To let invitations open it, run <code class="font-mono">kod register</code> once.</p>
  {:else}
    <p class="mt-5 max-w-[62ch]">On Linux and macOS, run this in a terminal. It checks what it downloads, and puts kod into your home folder.</p>
    <div class="mt-3 flex items-center gap-3 rounded-lg border border-line-strong bg-deep py-2 pr-2 pl-5">
      <code class="min-w-0 flex-1 overflow-x-auto py-1.5 font-mono text-[14px] whitespace-nowrap">{script}</code>
      <button class="btn btn-small" onclick={copy}>{copied ? 'Copied' : 'Copy'}</button>
    </div>
  {/if}
  <details class="mt-6 max-w-md">
    <summary class="text-sm font-medium">All downloads</summary>
    <ul class="rows mt-3 border-y border-line text-sm">
      {#each files as file (file.system)}
        <li class="flex items-center justify-between gap-4 py-2.5"><a class="link" href={file.url}>{names[file.system]}</a><span class="text-muted tabular-nums">{size(file.size)}</span></li>
      {/each}
    </ul>
    <p class="mt-3 text-sm text-muted">Linux needs glibc 2.35 or newer. On macOS, use the command, as the system refuses programs that a browser has downloaded and that are not signed. <a class="link" href="{code}/releases/tag/v{release.version}">Checksums and kod-server</a></p>
  </details>
{:else}
  <p class="mt-4 max-w-[62ch] text-muted">kod is at an early stage. It runs on Linux, macOS and Windows. <a class="link" href="{code}#install">The README</a> says how to install it, or how to build it yourself.</p>
{/if}
