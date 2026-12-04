<script lang="ts">
  let { name, size = '1.5rem' }: { name: string; size?: string } = $props();
  const paths: Record<string, string> = {
    search: 'M11 4a7 7 0 1 0 0 14a7 7 0 0 0 0-14zM20 20l-4-4',
    gear: 'M12 9a3 3 0 1 0 0 6a3 3 0 0 0 0-6zM19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3a1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5a1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8a1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1a1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5a1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z',
    plus: 'M12 5v14M5 12h14',
    grid: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
    restart: 'M4 12a8 8 0 1 0 2.3-5.7M4 4v4h4',
    play: 'M7 4.5v15l12.5-7.5z',
    rewind: 'M11 6l-8 6l8 6zM21 6l-8 6l8 6z',
    forward: 'M13 6l8 6l-8 6zM3 6l8 6l-8 6z',
    playpause: 'M3 5v14l9-7zM15 5v14M20 5v14',
    menu: 'M4 7h16M4 12h16M4 17h16',
    check: 'M5 12.5l4.5 4.5L19 7.5',
    back: 'M15 5l-7 7l7 7',
    chevron: 'M9 5l7 7l-7 7',
    folder: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
    film: 'M4 4h16v16H4zM4 8h16M4 16h16M8 4v16M16 4v16',
    external: 'M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5',
    phone: 'M7 2h10a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1zM11 18h2',
    tv: 'M3 5h18v12H3zM8 21h8',
    power: 'M12 3v8M6.3 6.3a8 8 0 1 0 11.4 0',
    moon: 'M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z',
    volup: 'M4 9v6h4l5 4V5L8 9zM16 9a4 4 0 0 1 0 6M18.5 6.5a8 8 0 0 1 0 11',
    voldown: 'M4 9v6h4l5 4V5L8 9zM16 9a4 4 0 0 1 0 6',
    mute: 'M4 9v6h4l5 4V5L8 9zM17 9l5 5M22 9l-5 5',
    cast: 'M3 17a4 4 0 0 1 4 4M3 13a8 8 0 0 1 8 8M3 9a12 12 0 0 1 12 12M3 6V5a1 1 0 0 1 1-1h16a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-5',
    backspace: 'M21 5H8l-6 7l6 7h13zM17 9l-6 6M11 9l6 6',
    space: 'M4 10v4h16v-4',
    close: 'M6 6l12 12M18 6L6 18',
    usb: 'M12 2v16M8 6l4-4l4 4M7 11v3l5 3M17 9v3l-5 3M12 18a2 2 0 1 0 0 4a2 2 0 0 0 0-4z',
    live: 'M12 10a2 2 0 1 0 0 4a2 2 0 0 0 0-4zM7.8 7.8a6 6 0 0 0 0 8.4M16.2 7.8a6 6 0 0 1 0 8.4M5 5a10 10 0 0 0 0 14M19 5a10 10 0 0 1 0 14',
  };
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 24 24"
  fill={name === 'play' || name === 'rewind' || name === 'forward' ? 'currentColor' : 'none'}
  stroke="currentColor"
  stroke-width="2"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
>
  <path d={paths[name] ?? ''} />
</svg>
