<script lang="ts">
  import Page from '@/lib/Page.svelte';
  import { session } from '@/lib/state.svelte';

  const name = $derived(session.info?.name ?? 'this server');
  const parts = [
    {
      title: 'What is kept',
      items: [
        'Your username, and your email address if you gave one.',
        'Your password, only as a hash that nobody can turn back. The key for two-step sign-in is encrypted.',
        'If you sign in with GitHub or another provider: your ID there, and the name that your account has there.',
        'Your rooms: an ID, when it was made, who may enter, and the name that you gave it here.',
        'Your friends and requests, and invitations to rooms for a week.',
        'The public key of each computer on which you use kod, and the day it was used last.',
      ],
    },
    {
      title: 'What it sees while you work',
      items: [
        'Who is in which room, since when, and how much they send. It is gone when the room closes.',
        'Your internet address, which it needs to answer you and to stop attacks. It counts requests by address for an hour. The log of the server has addresses too.',
      ],
    },
    {
      title: 'What it can’t see',
      items: ['Your code, the names of your files and projects, what you type, and the links of your rooms. All of that is encrypted between the computers of the people in a room.'],
    },
    {
      title: 'Cookies and others',
      items: [
        'There is one cookie that keeps you signed in, and a few that last minutes while you sign in. Your browser remembers whether you like it dark.',
        'There is no advertising, no statistics program, and nothing on these pages is loaded from elsewhere.',
        'Mails go out through a mail service, which sees your address and the mail.',
        'To show the newest version of kod, the server asks GitHub. Your browser doesn’t, until you download it.',
      ],
    },
    {
      title: 'Your data is yours',
      items: [
        'You can download all of it, and delete your account, on the page of your account. Nobody has to help you with that.',
        'Backups have deleted accounts for some time longer, until they are replaced by newer ones.',
      ],
    },
  ];
</script>

<Page title="Privacy" text="What {name} knows about you, in plain words.">
  <div class="max-w-[65ch] space-y-9">
    {#each parts as part (part.title)}
      <section>
        <h2 class="text-lg">{part.title}</h2>
        <ul class="mt-3 list-disc space-y-2 pl-5 text-muted marker:text-faint">{#each part.items as item (item)}<li>{item}</li>{/each}</ul>
      </section>
    {/each}
    <p class="text-sm text-muted">Anyone can run this server, and whoever runs {name} can change it. <a class="link" href="https://github.com/rakunlabs/kod-cafe">This is what it is made of</a>.{#if session.me}{" "}<a class="link" href="/account">Your account</a>{/if}</p>
  </div>
</Page>
