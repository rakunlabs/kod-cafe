<script lang="ts">
  import Sealed from '@/lib/Sealed.svelte';
  import { session } from '@/lib/state.svelte';
  import dark from '@/assets/room-dark.webp';
  import light from '@/assets/room-light.webp';

  const code = 'https://github.com/rakunlabs/kod';
  const steps = [
    { title: 'Open your folder', text: 'Make a room for it in kod. You choose whether others can write, and who may enter.' },
    { title: 'Send the link', text: 'Whoever gets it opens it in their own kod. They need no copy of the project, and no language server.' },
    { title: 'Work on it', text: 'You see the cursors of the others as they type. Undo only takes back what you have done yourself.' },
  ];
</script>

<svelte:head><title>{session.info?.name ?? 'kod.cafe'}: write code together</title></svelte:head>

<main class="w-full overflow-x-clip">
  <section class="mx-auto max-w-5xl px-5 pt-14 sm:pt-20">
    <h1 class="max-w-[15ch] text-[2.6rem] leading-[1.05] tracking-[-0.035em] sm:text-6xl">Several people, one folder of code.</h1>
    <p class="mt-5 max-w-[52ch] text-lg leading-7 text-muted">kod is a code editor. In a room, you and others write in the same files at the same time, and everybody can bring their own AI agents. The files stay on your computer.</p>
    <div class="mt-7 flex flex-wrap gap-3">
      {#if session.me}
        <a class="btn btn-main" href="/rooms">Your rooms</a>
      {:else if session.info?.signup}
        <a class="btn btn-main" href={session.info.signup === 'mail' && session.info.password === 'shown' ? '/signup' : '/login'}>Create an account</a>
      {/if}
      <a class="btn {session.me || session.info?.signup ? '' : 'btn-main'}" href="/#get">Get kod</a>
    </div>
  </section>

  <figure class="mx-auto mt-12 max-w-6xl px-2 sm:px-5">
    <img src={light} alt="A Rust file in kod. Bob's cursor, with his name above it, is in the middle of a function." width="1600" height="1013" class="aspect-square w-full rounded-lg border border-line-strong object-cover object-[36%_0] sm:aspect-auto dark:hidden" />
    <img src={dark} alt="A Rust file in kod. Bob's cursor, with his name above it, is in the middle of a function." width="1600" height="1013" class="hidden aspect-square w-full rounded-lg border border-line-strong object-cover object-[36%_0] sm:aspect-auto dark:block" />
    <figcaption class="mt-2 px-3 text-sm text-muted">The window of Ada, while Bob types in the same file.</figcaption>
  </figure>

  <section class="mx-auto mt-24 max-w-5xl px-5" aria-labelledby="how">
    <h2 id="how" class="text-3xl">How a room works</h2>
    <dl class="rows mt-6 border-y border-line">
      {#each steps as step (step.title)}
        <div class="grid gap-x-8 gap-y-1 py-5 sm:grid-cols-[14rem_1fr]">
          <dt class="font-medium">{step.title}</dt>
          <dd class="max-w-[60ch] text-muted">{step.text}</dd>
        </div>
      {/each}
    </dl>
  </section>

  <section class="mt-24 border-y border-line bg-layer py-16" aria-labelledby="server">
    <div class="mx-auto max-w-5xl px-5">
      <h2 id="server" class="max-w-[24ch] text-3xl">This server passes your code on, and can't read it</h2>
      <p class="mt-4 mb-8 max-w-[62ch] text-muted">Everything is encrypted between the people in the room. The key is in the part of the link after <code class="font-mono text-[0.95em] text-text">#</code>, which no program sends to a server. What it does see: who is in which room, when, and how much they send.</p>
      <Sealed />
    </div>
  </section>

  <section class="mx-auto mt-20 max-w-5xl px-5" aria-labelledby="agents">
    <div class="grid items-start gap-x-14 gap-y-6 md:grid-cols-[1fr_1.1fr]">
      <div>
        <h2 id="agents" class="text-3xl">Bring your own agents</h2>
        <p class="mt-4 max-w-[55ch] text-muted">kod has no AI of its own. Your agents connect to your window over MCP, as many as you like, and work in the room with what you may do there. You keep your own model and your own bill. The owner of the room can let agents only read, or keep them out.</p>
      </div>
      <ul class="rows rounded-lg border border-line-strong text-sm" aria-label="Who is in a room, for example">
        {#each [['bg-link', 'Ada', 'Owner'], ['bg-string', 'Bob', 'src/cart.rs'], ['bg-string', 'Bob / OpenCode', 'src/price.rs'], ['bg-keyword', 'Eve', 'README.md']] as [color, name, where] (name)}
          <li class="flex items-center gap-3 px-4 py-3"><span class="size-2 {color}"></span><span class="font-medium">{name}</span><span class="ml-auto text-muted">{where}</span></li>
        {/each}
      </ul>
    </div>
  </section>

  <section id="get" class="mx-auto mt-24 max-w-5xl scroll-mt-8 px-5" aria-labelledby="get-title">
    <h2 id="get-title" class="text-3xl">Get kod</h2>
    <p class="mt-4 max-w-[62ch] text-muted">kod is at an early stage and has no release yet, so for now you build it yourself. It runs on Linux, macOS and Windows, and needs <a class="link" href="https://rustup.rs">Rust</a> and <a class="link" href="https://ziglang.org/download/">Zig</a> for that. <a class="link" href="{code}#develop">The README</a> has the details.</p>
    <pre class="mt-5 overflow-x-auto rounded-lg border border-line-strong bg-deep px-5 py-4 font-mono text-[14px] leading-7"><code>git clone {code}
cd kod
make build</code></pre>
  </section>

  <section class="mx-auto mt-24 mb-20 max-w-5xl px-5" aria-labelledby="own">
    <h2 id="own" class="text-3xl">Or run all of it yourself</h2>
    <p class="mt-4 max-w-[62ch] text-muted">The editor, the server that passes messages on, and these pages are open source, under the MIT license. One command sets the server up on your own computer. The link of a room says which server it is on, so your guests don't have to set anything.</p>
    <p class="mt-5 flex flex-wrap gap-x-6 gap-y-2"><a class="link" href={code}>The editor and its server</a><a class="link" href="{code}-cafe">These pages</a><a class="link" href="{code}/blob/main/docs/protocol.md">The protocol</a></p>
  </section>
</main>

<footer class="border-t border-line">
  <div class="mx-auto flex max-w-5xl flex-wrap justify-between gap-3 px-5 py-6 text-sm text-muted">
    <span>{session.info?.name ?? 'kod.cafe'}{session.info?.version && session.info.version !== 'v0.0.0' ? ' ' + session.info.version : ''}</span>
    <a class="link" href="{code}-cafe/issues">Report a problem</a>
  </div>
</footer>
