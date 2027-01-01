// Before anything is drawn, so that it doesn't flash.
try {
  const chosen = localStorage.getItem('kod.theme');
  const dark = chosen ? chosen === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches;
  document.documentElement.classList.toggle('dark', dark);
} catch {}
