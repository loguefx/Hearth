// Time zone names and the region → city picker, shared by Setup and Settings.
import { api } from './api';
import { attempt, ui } from './store.svelte';

export interface TZInfo {
  zone: string;
  zones: string[];
  canChange: boolean;
}

// The everyday names, so most people don't scroll through ~150 places in "America".
export const usCanada: [string, string][] = [
  ['Eastern', 'America/New_York'],
  ['Central', 'America/Chicago'],
  ['Mountain', 'America/Denver'],
  ['Arizona', 'America/Phoenix'],
  ['Pacific', 'America/Los_Angeles'],
  ['Alaska', 'America/Anchorage'],
  ['Hawaii', 'Pacific/Honolulu'],
  ['Atlantic', 'America/Halifax'],
  ['Newfoundland', 'America/St_Johns'],
];

// "America/Argentina/Buenos_Aires" → region "America", place "Argentina · Buenos Aires"
export const tzRegion = (z: string) => (z.includes('/') ? z.split('/')[0] : 'UTC');
export const tzPlace = (z: string) => (z.includes('/') ? z.split('/').slice(1).join(' · ') : z).replaceAll('_', ' ');

/** A friendly name: "Pacific" for the common ones, else the city. */
export function tzName(z: string) {
  return usCanada.find(([, x]) => x === z)?.[0] ?? tzPlace(z);
}

/** The current time in a zone, e.g. "9:41 PM". */
export function timeIn(zone: string, now = new Date()) {
  try {
    return new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit', timeZone: zone }).format(now);
  } catch {
    return '';
  }
}

export async function setZone(zone: string): Promise<boolean> {
  return (await attempt(api.setTimezone(zone), "Couldn't change the time zone")) !== undefined;
}

/** Open the full region → city picker. `chosen` runs after a zone is set. */
export function pickZone(tz: TZInfo, chosen: (zone: string) => void, withShortlist = true) {
  const choose = async (z: string) => {
    if (await setZone(z)) chosen(z);
  };
  const regions = [...new Set(tz.zones.map(tzRegion))];
  const common = usCanada.filter(([, z]) => tz.zones.includes(z));
  ui.menu = {
    title: 'Time zone',
    items: [
      ...(withShortlist && common.length
        ? [
            {
              label: 'United States & Canada',
              run: () => {
                ui.menu = {
                  title: 'United States & Canada',
                  items: common.map(([name, z]) => ({ label: `${name} · ${timeIn(z)}`, run: () => choose(z) })),
                };
              },
            },
          ]
        : []),
      ...regions.map((region) => ({
        label: region,
        run: () => {
          const zones = tz.zones.filter((z) => tzRegion(z) === region);
          if (zones.length === 1) return choose(zones[0]);
          ui.menu = { title: region, items: zones.map((z) => ({ label: tzPlace(z), run: () => choose(z) })) };
        },
      })),
    ],
  };
}
