export function size(bytes: number) {
  const units = ['B', 'kB', 'MB', 'GB', 'TB'];
  let unit = 0;
  while (bytes >= 1000 && unit < units.length - 1) {
    bytes /= 1000;
    unit++;
  }
  return `${unit ? bytes.toFixed(1) : bytes} ${units[unit]}`;
}

/** How long ago, from seconds since 1970. */
export function ago(seconds: number) {
  const minutes = Math.floor((Date.now() / 1000 - seconds) / 60);
  if (minutes < 1) return 'less than a minute';
  if (minutes < 60) return `${minutes} min`;
  if (minutes < 48 * 60) return `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
  return `${Math.floor(minutes / 60 / 24)} days`;
}

export const day = (time: number | string) =>
  new Date(time).toLocaleDateString('en', { day: 'numeric', month: 'short', year: 'numeric' });

export const many = (count: number, one: string, more = one + 's') => `${count} ${count === 1 ? one : more}`;
