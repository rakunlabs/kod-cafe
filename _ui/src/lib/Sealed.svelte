<script lang="ts">
  import { onMount } from 'svelte';

  let text = $state('fn total(cart: &[Item]) -> u32 {\n    cart.iter().map(|item| item.price).sum()\n}');
  let sealed = $state('');
  let bytes = $state(0);
  let key: CryptoKey | undefined;
  let turn = 0;

  onMount(async () => {
    // Only there over HTTPS and on the same computer.
    key = await crypto.subtle?.generateKey({ name: 'AES-GCM', length: 256 }, false, ['encrypt']);
    seal();
  });

  async function seal() {
    if (!key) return;
    const own = ++turn;
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const out = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, new TextEncoder().encode(text)));
    if (own !== turn) return;
    bytes = out.length;
    sealed = Array.from(out.slice(0, 160), (byte) => byte.toString(16).padStart(2, '0')).join(' ') + (out.length > 160 ? ' …' : '');
  }
</script>

<div class="grid overflow-hidden rounded-lg border border-line-strong md:grid-cols-2">
  <div class="flex flex-col bg-base">
    <label for="sealed-in" class="border-b border-line px-4 py-2.5 text-sm font-medium">What you write</label>
    <textarea id="sealed-in" rows="7" maxlength="600" spellcheck="false" bind:value={text} oninput={seal} class="min-h-44 w-full flex-1 resize-none bg-transparent px-4 py-3 font-mono text-[14px] leading-6 focus-visible:-outline-offset-2"></textarea>
  </div>
  <div class="flex flex-col border-t border-line-strong bg-deep md:border-t-0 md:border-l">
    <div class="flex justify-between border-b border-line px-4 py-2.5 text-sm"><span class="font-medium">What the server gets</span><span class="text-muted tabular-nums">{bytes} bytes</span></div>
    <p class="h-44 overflow-hidden px-4 py-3 font-mono text-[14px] leading-6 break-words text-muted md:h-auto md:flex-1" aria-hidden="true">{sealed}</p>
  </div>
</div>
<p class="mt-3 text-sm text-muted">Your browser encrypts this right now, with a key that it has just made. Nothing is sent. kod does the same with the <a class="link" href="https://noiseprotocol.org">Noise protocol</a>.</p>
