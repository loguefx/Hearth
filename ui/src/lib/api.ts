// Typed client for hearthd.

export interface CECStatus {
  available: boolean;
  device?: string;
  adapter?: string;
  physAddr?: string;
  tvName?: string;
  keySource?: string;
  tvOn?: boolean;
  message: string;
}

// For You: titles you can watch, from your history across every service.
export interface ForYouCard {
  tmdbId?: number;
  type: 'movie' | 'tv';
  name: string;
  year?: string;
  poster?: string;
  overview?: string;
  services: { appId?: string; name: string; itemId?: string }[];
  listed?: boolean;
}
export interface ForYouRow {
  id: string;
  title: string;
  items: ForYouCard[];
}

// Hearth Channels: the Jellyfin library as always-on channels.
export interface ChannelDef {
  id?: string;
  number?: string;
  name: string;
  kind: 'series' | 'genre' | 'movies' | 'all';
  values?: string[];
  shuffle: boolean;
  epoch?: number;
}

// Watch together between Hearth TVs (docs/ui/08-watch-together.md).
export interface PartyMember {
  id: string;
  name: string;
  host?: boolean;
  video: boolean;
  sound: boolean;
  volume: number;
  waiting?: boolean;
  delay: number;
  delayAuto?: boolean;
  audio: number;
  sub: number;
  canHost?: boolean;
  inStep?: boolean;
  sleepAt?: number;
  sleepEnd?: boolean;
  wallCol?: number;
  wallRow?: number;
  friend?: boolean;
}
export interface PartyTrack {
  id: number;
  type: 'audio' | 'sub';
  lang?: string;
  title?: string;
  codec?: string;
}
export interface PartyView {
  id: string;
  hostId: string;
  hostName: string;
  kind: 'jellyfin' | 'local' | 'live' | 'check' | 'room' | 'web';
  source?: string; // web: the app
  title: string;
  artwork?: string;
  live?: boolean;
  state: { playing: boolean; pos: number; at: number };
  members: PartyMember[];
  tracks?: PartyTrack[];
  note?: string;
  noteAt?: number;
  ended?: boolean;
  seq?: number;
  queue?: QueueItem[];
  wallCols?: number;
  wallRows?: number;
}
export interface QueueItem {
  entry: string;
  kind: string;
  source: string;
  title: string;
  subtitle?: string;
  artwork?: string;
  by?: string;
}
export interface SavedParty {
  id: string;
  name: string; // "Friday night"
  kind: string;
  title: string;
  artwork?: string;
  pos: number;
  members: PartyMember[];
  at: string;
}
export interface PartyAd {
  id: string;
  hostId: string;
  hostName: string;
  title: string;
  artwork?: string;
  count: number;
}
export interface PartyInfo {
  party?: PartyView;
  nearby: PartyAd[];
  tvs: { id: string; name: string }[];
  canHost: boolean;
  me: string;
  soundDelay: number;
  soundDelayAuto: boolean;
  saved: SavedParty[];
  app?: string; // a streaming app is open on a title here
}
export interface PartySwitch {
  video?: boolean;
  sound?: boolean;
  volume?: number;
  audio?: number;
  sub?: number;
  delay?: number;
  delayAuto?: boolean;
  sleep?: number;
  sleepEnd?: boolean;
}

export interface Accessibility {
  textSize: '' | 'large' | 'larger';
  highContrast: boolean;
  speak: boolean;
  speakRate: number;
  subSize: number;
  subStyle: '' | 'box' | 'yellow';
  subAlways: boolean;
}

export interface Settings {
  setupDone: boolean;
  language: string;
  tvName: string;
  theme: 'dark' | 'light';
  accent: '' | 'blue' | 'violet' | 'rose' | 'amber' | 'green' | 'teal';
  artTint: boolean;
  screensaver: number; // minutes, 0 = off
  screensaverStyle: '' | 'fire' | 'fire-sound';
  partyAddress: string;
  remoteAddress: string;
  freeTV: string; // country code, '' = off
  lists: { id: string; name: string; url: string; guide?: string }[] | null;
  profilesAsk: boolean;
  tmdbSet: boolean;
  overscan: number;
  standby: { withTV: boolean; idleHours: number; deepMins: number };
  display: { mode: string; matchRate: boolean; hdr: boolean };
  passthrough: boolean;
  homeAssistant?: { webhook: string };
  accessibility: Accessibility;
  region: string;
  reduceMotion: boolean;
  navSound: boolean;
  installed: string[];
  hidden: string[];
  sources: string[];
  mediaDirs: string[];
  historyEnabled: boolean;
  historyOff: string[];
  maxRunningApps: number;
  cec: {
    enabled: boolean;
    powerOnTV: boolean;
    switchInput: boolean;
    pauseOnTVOff: boolean;
    standbyTVOnPowerOff: boolean;
    volumeViaTV: boolean;
    device: string;
  };
  casting: { youtube: boolean; airplay: boolean; dlna: boolean; jellyfin: boolean; spotify: boolean; guests: 'ask' | 'allow' | 'block' };
  updates: { auto: boolean; channel: 'stable' | 'beta'; feed: string };
}

export interface UpdateStatus {
  current: string;
  latest?: string;
  available: boolean;
  notes?: string;
  checked?: string;
  state: 'idle' | 'checking' | 'downloading' | 'installing' | 'restarting' | 'error';
  progress?: number;
  error?: string;
  configured: boolean;
  canInstall: boolean;
  reason?: string;
  feed?: string;
}

export interface State {
  version: string;
  dev: boolean;
  mode: string;
  settings: Settings;
  jellyfin: { connected: boolean; server: string; user: string };
  cec: CECStatus;
  browser: { name: string; chromium: boolean };
  mpv: boolean;
  voice: boolean;
  remoteUrl: string;
  running: string[];
  profile: Profile;
  profileCount: number;
  parentPIN: boolean;
}

/** A Hearth profile: a person in this home (not an app account). */
export interface Profile {
  id: string;
  name: string;
  color: string;
  jellyfinUser?: string;
  /** Kids profile: only its apps, ratings up to maxAge, dailyMinutes a day (0 = no limit). */
  kids: boolean;
  /** Switching to it needs the parent PIN. */
  locked: boolean;
  apps?: string[];
  maxAge?: number;
  dailyMinutes?: number;
  usedToday: number;
  /** Minutes allowed today, with extra time given (0 = no limit). */
  allowed: number;
  /** Kids: no watching from bedtime until wakeUp ("20:00", "07:00"). */
  bedtime?: string;
  wakeUp?: string;
  /** It's bedtime now. */
  asleep?: boolean;
}
export type ProfileRules = Pick<Profile, 'kids' | 'locked' | 'apps' | 'maxAge' | 'dailyMinutes' | 'bedtime' | 'wakeUp'>;

export interface AppInfo {
  id: string;
  name: string;
  category: string;
  kind: 'native' | 'web' | 'leanback' | 'custom';
  url?: string;
  color: string;
  ink: string;
  description: string;
  maxQuality: string;
  casting: string;
  remote: string;
  size: string;
  live?: boolean;
  builtin?: boolean;
  source: string;
  installed: boolean;
  available: boolean;
  /** A Flathub app downloading (it joins Home when done). */
  downloading?: boolean;
  /** Installed from Flathub on demand. */
  flatpak?: string;
  note?: string;
}

export interface NowPlaying {
  title: string;
  subtitle?: string;
  app?: string;
  artwork?: string;
  position: number;
  duration: number;
  paused: boolean;
  seekable: boolean;
}

export interface LiveChannel {
  id: string;
  number: string;
  name: string;
  logo?: string;
  hd?: boolean;
  source: string;
}
export interface LiveProgram {
  id: string;
  channelId: string;
  title: string;
  episode?: string;
  summary?: string;
  image?: string;
  start: string;
  end: string;
  recording?: boolean;
}
export interface LiveGuide {
  from: string;
  hours: number;
  channels: LiveChannel[];
  programs: LiveProgram[];
  errors: string[];
}
export interface LiveRecording {
  id: string;
  programId: string;
  channelId: string;
  channelName: string;
  title: string;
  episode?: string;
  start: string;
  end: string;
  state: 'scheduled' | 'recording' | 'done' | 'failed';
  where: string;
  error?: string;
}

/** Spotify Connect: what's playing on the TV. */
export interface SpotifyNow {
  active: boolean;
  playing: boolean;
  title: string;
  artists: string;
  album: string;
  cover?: string;
  client?: string;
  duration: number;
  position: number;
}

export interface SoundOutput {
  id: string;
  name: string;
  detail?: string;
  current: boolean;
}
export interface SoundStatus {
  available: boolean;
  outputs: SoundOutput[];
  volume: number;
  muted: boolean;
  receiver?: string;
  codecs: string[];
}
export interface DisplayMode {
  id: string;
  width: number;
  height: number;
  refresh: number;
  label: string;
  current: boolean;
}
export interface DisplayStatus {
  available: boolean;
  output?: string;
  screen?: string;
  modes: DisplayMode[];
  current?: string;
  auto: boolean;
}
export interface BtDevice {
  address: string;
  name: string;
  kind: 'audio' | 'remote' | 'keyboard' | 'gamepad' | 'phone' | 'other';
  paired: boolean;
  connected: boolean;
  battery?: number;
}
export interface BtStatus {
  available: boolean;
  powered: boolean;
  scanning: boolean;
  devices: BtDevice[];
  message?: string;
}

export interface Tile {
  id: string;
  appId: string;
  appName: string;
  color: string;
  ink: string;
  title: string;
  subtitle: string;
  url: string;
  showUrl?: string;
  artwork?: string;
  position: number;
  duration: number;
  live?: boolean;
  exact: boolean;
  source: 'web' | 'local' | 'jellyfin';
  updatedAt: string;
}

export interface SearchResult {
  kind: 'app' | 'jellyfin' | 'title';
  /** For films and shows (TMDB): the services that carry it; appId when Hearth has the app. */
  services?: { appId?: string; name: string; itemId?: string }[];
  id: string;
  title: string;
  subtitle: string;
  artwork?: string;
  color?: string;
  ink?: string;
}

export interface FileEntry {
  name: string;
  path: string;
  dir: boolean;
  size?: number;
}

export interface SystemInfo {
  model: string;
  cpu: string;
  cores: number;
  memoryMB: number;
  arch: string;
  kernel: string;
  hwDecode: string[] | null;
  tier: number;
  tierNote: string;
  addresses: string[] | null;
  hostname: string;
}

export interface WifiNetwork {
  ssid: string;
  signal: number;
  secure: boolean;
  active: boolean;
}

export interface WifiStatus {
  available: boolean;
  connected?: string;
  ethernet: boolean;
  message?: string;
}

export interface JfCard {
  id: string;
  type: 'Movie' | 'Series' | 'Season' | 'Episode' | 'Video' | string;
  title: string;
  subtitle?: string;
  overview?: string;
  poster?: string;
  wide?: string;
  backdrop?: string;
  progress?: number;
  position?: number;
  minutes?: number;
  played?: boolean;
  year?: number;
  rating?: string;
  season?: number;
  episode?: number;
  seriesId?: string;
  logo?: string;
  posterHash?: string;
  wideHash?: string;
  backdropHash?: string;
}

/** A Home banner item: something to resume, the next episode, or something new. */
export interface Featured extends JfCard {
  reason: 'resume' | 'next' | 'new';
}

/** "New for you": something new about a show you watch in a streaming app. */
export interface NewItem {
  show: string;
  appId: string;
  appName: string;
  color: string;
  ink: string;
  kind: 'new-season' | 'new-episode' | 'upcoming';
  label: string;
  episode?: string;
  poster?: string;
  backdrop?: string;
  date: string;
  url: string;
}

export interface JfHome {
  server: string;
  resume: JfCard[];
  nextUp: JfCard[];
  libraries: { id: string; name: string; type: string; latest: JfCard[] }[];
}

export interface JfItem {
  item: JfCard;
  seasons?: JfCard[];
  season?: string;
  episodes?: JfCard[];
  next?: JfCard;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
    /** The parent PIN is needed (a kids profile is in use). */
    public pin = false,
  ) {
    super(message);
  }
}

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(res.status, data.error || res.statusText, !!data.pin);
  return data as T;
}

const get = <T>(p: string) => req<T>('GET', p);
const post = <T = { ok: boolean }>(p: string, body: unknown = {}) => req<T>('POST', p, body);

export interface ShareInfo { id: string; name: string; kind: 'smb' | 'nfs'; server: string; path: string; user: string; mounted: boolean; error?: string }
export interface UpdateNews { app?: { version: string; from: string; notes: string; at: string; rolledBack?: boolean }; system?: string }
export interface HwItem { id: string; title: string; auto: '' | 'ok' | 'warn' | 'fail'; found: string; ask: string; try: string; answer: '' | 'yes' | 'no'; note: string }
export interface InstallDisk { path: string; name: string; size: number; kind: string; parts: string[] | null; tooSmall: boolean; removable: boolean }
export interface InstallStatus { state: '' | 'running' | 'done' | 'failed'; step: string; percent: number; disk: string; error: string }
export interface InstallInfo { available: boolean; reason?: string; source?: string; disks?: InstallDisk[]; status: InstallStatus }

export const api = {
  state: () => get<State>('/api/state'),
  settings: (patch: Partial<Settings> | Record<string, unknown>) => post<Settings>('/api/settings', patch),
  catalog: () => get<{ apps: AppInfo[]; installed: AppInfo[]; sourceErrors: Record<string, string> }>('/api/catalog'),
  refreshCatalog: () => post<{ apps: AppInfo[]; installed: AppInfo[]; sourceErrors: Record<string, string> }>('/api/catalog/refresh'),
  install: (id: string) => post<{ ok?: boolean; state?: 'downloading' }>('/api/apps/install', { id }),
  uninstall: (id: string) => post('/api/apps/uninstall', { id }),
  signOut: (id: string) => post('/api/apps/signout', { id }),
  sound: () => get<SoundStatus>('/api/sound'),
  setSound: (patch: { output?: string; volume?: number; muted?: boolean }) => post<SoundStatus>('/api/sound', patch),
  display: () => get<DisplayStatus>('/api/display'),
  setDisplay: (mode: string, keep: boolean) => post<DisplayStatus>('/api/display', { mode, keep }),
  bluetooth: () => get<BtStatus>('/api/bluetooth'),
  btAction: (action: 'scan' | 'pair' | 'connect' | 'disconnect' | 'forget' | 'power', address = '', on = false) =>
    post<BtStatus>('/api/bluetooth', { action, address, on }),
  order: (ids: string[]) => post('/api/apps/order', { ids }),
  open: (id: string, url?: string) => post('/api/apps/open', { id, url }),
  continue: () => get<Tile[]>('/api/continue'),
  openContinue: (id: string, mode: 'resume' | 'restart' | 'show') => post('/api/continue/open', { id, mode }),
  removeContinue: (id: string) => post('/api/continue/remove', { id }),
  clearHistory: (appId = '') => post('/api/watch/clear', { appId }),
  jfLogin: (server: string, username: string, password: string) => post<State>('/api/jellyfin/login', { server, username, password }),
  jfLogout: () => post<State>('/api/jellyfin/logout'),
  jfPlay: (id: string) => post('/api/jellyfin/play', { id }),
  search: (q: string) => get<SearchResult[]>('/api/search?q=' + encodeURIComponent(q)),
  files: (path = '') => get<{ path: string; entries: FileEntry[] }>('/api/files?path=' + encodeURIComponent(path)),
  playFile: (path: string) => post('/api/files/play', { path }),
  key: (key: string) => post('/api/input', { key }),
  text: (text: string) => post('/api/input/text', { text }),
  cast: (url: string, from: string) => post('/api/cast', { url, from }),
  home: () => post('/api/home'),
  devices: () => get<{ id: string; name: string; paired: string; lastSeen: string }[]>('/api/devices'),
  removeDevice: (id: string) => post('/api/devices/remove', { id }),
  cec: () => get<CECStatus>('/api/cec'),
  cecAction: (action: 'wake' | 'standby' | 'rescan') => post<CECStatus>('/api/cec/action', { action }),
  system: () => get<SystemInfo>('/api/system'),
  power: (action: 'reboot' | 'poweroff') => post('/api/system/power', { action }),
  factoryReset: () => post('/api/system/reset', { confirm: 'erase' }),
  shares: () => get<{ shares: ShareInfo[] | null; canMount: boolean }>('/api/shares'),
  shareAdd: (sh: { name: string; kind: 'smb' | 'nfs'; server: string; path: string; user: string; password: string }) =>
    post<{ mounted: boolean; error?: string }>('/api/shares', sh),
  shareRemove: (id: string) => post('/api/shares/remove', { id }),
  shareRetry: (id: string) => post('/api/shares/retry', { id }),
  privacy: () => get<{ keeps: { what: string; detail: string; size?: number }[]; sends: { to: string; what: string; when: string; setting?: string }[] }>('/api/privacy'),
  profileErase: (id: string) => post('/api/profiles/erase', { id }),
  powerUse: () => get<{ week: { on: number; asleep: number; deep: number }; deepSleep: boolean }>('/api/power'),
  hwCheck: () => get<{ items: HwItem[] }>('/api/hwcheck'),
  hwAnswer: (id: string, answer: 'yes' | 'no' | '') => post('/api/hwcheck', { id, answer }),
  news: () => get<UpdateNews>('/api/news'),
  newsSeen: () => post('/api/news/seen', {}),
  speak: (text: string) => post('/api/speak', { text }),
  diskInstall: () => get<InstallInfo>('/api/install'),
  diskInstallStart: (disk: string) => post('/api/install', { disk, confirm: 'erase' }),
  wifi: (scan = true) => get<{ status: WifiStatus; networks: WifiNetwork[]; error?: string }>('/api/wifi?scan=' + (scan ? '1' : '0')),
  wifiConnect: (ssid: string, password: string) => post<WifiStatus>('/api/wifi/connect', { ssid, password }),
  update: () => get<UpdateStatus>('/api/update'),
  checkUpdate: () => post<UpdateStatus>('/api/update/check'),
  installUpdate: () => post<UpdateStatus>('/api/update/install'),
  hello: () => get<{ tvName: string; paired: boolean; theme: string }>('/api/hello'),
  pairStart: (name: string) => post<{ id: string }>('/api/pair/start', { name }),
  pairInvite: () => post<{ url: string }>('/api/pair/invite'),
  pairAccept: (invite: string, name: string) =>
    post('/api/pair/accept', { invite, name, tz: Intl.DateTimeFormat().resolvedOptions().timeZone }),
  nowPlaying: () => get<NowPlaying | null>('/api/nowplaying'),
  seek: (position: number) => post('/api/player/seek', { position }),
  searchTV: (q: string) => post('/api/search/tv', { q }),
  standby: (action: 'sleep' | 'wake' | 'active') => post('/api/standby', { action }),
  setupStart: () => post<Record<string, string>>('/api/setup/start'),
  peers: (nearby = true) =>
    get<{ linked: { id: string; name: string; online: boolean }[]; nearby: { id: string; name: string; url: string }[] }>('/api/peers' + (nearby ? '' : '?nearby=0')),
  peersLinkStart: (url: string) => post<{ pairId: string }>('/api/peers/link/start', { url }),
  peersLinkFinish: (url: string, pairId: string, code: string) => post<{ id: string; name: string }>('/api/peers/link/finish', { url, pairId, code }),
  peersUnlink: (id: string) => post('/api/peers/unlink', { id }),
  together: () =>
    get<{ active: boolean; group: { GroupId: string; GroupName: string; Participants: string[] | null }; groups?: { GroupId: string; GroupName: string; State: string; Participants: string[] | null }[] }>('/api/together'),
  togetherStart: (itemId: string) => post('/api/together/start', { itemId }),
  togetherJoin: (groupId: string) => post('/api/together/join', { groupId }),
  togetherLeave: () => post('/api/together/leave'),
  spotify: () => get<SpotifyNow>('/api/spotify'),
  irState: () => get<{ receivers: { id: string; name: string }[]; learned: number; keys: string[] }>('/api/ir'),
  irLearn: () => post('/api/ir/learn'),
  irStop: () => post('/api/ir/stop'),
  irSave: (keys: Record<string, string>) => post('/api/ir/save', { keys }),
  homeAssistant: (webhook: string) => post('/api/homeassistant', { webhook }),
  liveGuide: (hours = 6) => get<LiveGuide>('/api/livetv?hours=' + hours),
  livePlay: (id: string) => post('/api/livetv/play', { id }),
  liveRecord: (id: string) => post('/api/livetv/record', { id }),
  liveRecordings: () => get<LiveRecording[]>('/api/livetv/recordings'),
  liveCancel: (id: string) => post('/api/livetv/cancel', { id }),
  liveTuner: (address: string) => post<{ name: string }>('/api/livetv/tuner', { address }),
  peersMove: (to: string) => post('/api/peers/move', { to }),
  setupStop: () => post('/api/setup/stop'),
  standbyState: () => get<{ standby: boolean; deepSleep: boolean }>('/api/standby'),
  slots: () => get<{ ab: boolean; current?: string; prepared?: string; updated?: string; 'rolled-back'?: string }>('/api/system/slots'),
  searchKey: (key: string) => post('/api/search/key', { key }),
  searchOpen: (appId: string, title: string) => post('/api/search/open', { appId, title }),
  castAnswer: (id: string, allow: boolean) => post('/api/cast/answer', { id, allow }),
  profiles: () => get<{ current: string; profiles: Profile[]; colors: string[]; pin: boolean; unlocked: boolean }>('/api/profiles'),
  profileAdd: (name: string, color = '') => post<Profile>('/api/profiles', { name, color }),
  profileUpdate: (id: string, patch: { name?: string; color?: string }) => post('/api/profiles/update', { id, ...patch }),
  profileRemove: (id: string) => post('/api/profiles/remove', { id }),
  profileSwitch: (id: string, pin = '') => post('/api/profiles/switch', { id, pin }),
  profileRules: (id: string, rules: ProfileRules) => post('/api/profiles/rules', { id, rules }),
  parentUnlock: (pin: string) => post('/api/parent/unlock', { pin }),
  parentPIN: (pin: string, next: string) => post('/api/parent/pin', { pin, new: next }),
  parentExtend: (minutes: number, pin: string) => post('/api/parent/extend', { minutes, pin }),
  pairFinish: (id: string, code: string) =>
    post('/api/pair/finish', { id, code, tz: Intl.DateTimeFormat().resolvedOptions().timeZone }),
  jfHome: () => get<JfHome>('/api/jellyfin/home'),
  featured: () => get<Featured[]>('/api/featured'),
  whatsNew: () => get<{ enabled: boolean; items: NewItem[] }>('/api/whatsnew'),
  jfLibrary: (id: string, start = 0) =>
    get<{ items: JfCard[]; total: number }>(`/api/jellyfin/library?id=${encodeURIComponent(id)}&start=${start}`),
  jfItem: (id: string, season?: string) =>
    get<JfItem>(`/api/jellyfin/item?id=${encodeURIComponent(id)}${season ? '&season=' + encodeURIComponent(season) : ''}`),
  jfDiscover: () => get<{ name: string; address: string; id: string }[]>('/api/jellyfin/discover'),
  jfPlayFrom: (id: string, restart: boolean) => post('/api/jellyfin/play', { id, restart }),
  timezone: () => get<{ zone: string; zones: string[]; canChange: boolean }>('/api/timezone'),
  setTimezone: (zone: string) => post('/api/timezone', { zone }),
  // Watch together between Hearth TVs
  party: () => get<PartyInfo>('/api/party'),
  partyStart: () => post('/api/party/start'),
  partyAdd: (id: string) => post('/api/party/add', { id }),
  partyJoin: (host: string) => post('/api/party/join', { host }),
  partyLeave: () => post('/api/party/leave'),
  partyEnd: () => post('/api/party/end'),
  partyControl: (action: 'pause' | 'play' | 'toggle' | 'seek', pos = 0) => post('/api/party/control', { action, pos }),
  partySwitch: (member: string, patch: PartySwitch) => post('/api/party/switch', { member, ...patch }),
  partySoundCheck: (tvs: string[] = []) => post<{ party: string; notReached: string[] }>('/api/party/soundcheck', { tvs }),
  partyNow: () => get<{ t: number; party: PartyView }>('/api/party/now'),
  forYou: (fresh = false) => get<{ rows: ForYouRow[]; needsKey?: boolean }>('/api/foryou' + (fresh ? '?fresh=1' : '')),
  forYouOpen: (appId: string, name: string, itemId = '') => post('/api/foryou/open', { appId, name, itemId }),
  watchlistAdd: (card: ForYouCard) => post<ForYouCard[]>('/api/watchlist', { add: card }),
  watchlistRemove: (tmdbId: number) => post<ForYouCard[]>('/api/watchlist', { remove: tmdbId }),
  channels: () => get<{ channels: ChannelDef[]; connected: boolean; genres?: string[]; series?: { id: string; name: string }[] }>('/api/channels'),
  saveChannels: (channels: ChannelDef[]) => post<ChannelDef[]>('/api/channels', { channels }),
  partyMove: (to: string) => post('/api/party/move', { to }),
  partyInviteFriends: (fresh = false) => post<{ code: string; link: string; title: string }>('/api/party/friends', { new: fresh }),
  partyJoinLink: (link: string) => post('/api/party/join-link', { link }),
  partyAddressTest: () => post('/api/party/address-test'),
  partyWall: (cols: number, rows: number, order: string[] = []) => post('/api/party/wall', { cols, rows, order }),
  fireplace: (on: boolean, everywhere = true) => post('/api/fireplace', { on, everywhere }),
  partyFind: (q: string) => get<QueueItem[]>('/api/party/find?q=' + encodeURIComponent(q)),
  partyQueue: (action: 'add' | 'remove' | 'top' | 'next', arg: { source?: string; entry?: string }) => post('/api/party/queue', { action, ...arg }),
  partyResume: (id: string) => post<{ party: string; notReached: string[] }>('/api/party/resume', { id }),
  partyForget: (id: string) => post('/api/party/forget', { id }),
  partyMusic: (tvs: string[] = []) => post<{ party: string; notReached: string[] }>('/api/party/music', { tvs }),
  sleep: () => get<{ at: number; end: boolean }>('/api/sleep'),
  setSleep: (minutes: number, end = false) => post<{ at: number; end: boolean }>('/api/sleep', { minutes, end }),
  partyMyDelay: (delay: number | null) => post('/api/party/mydelay', delay === null ? { auto: true } : { delay }),
};
