const paths = {
  // lucide-static 0.544.0, see public/assets/Lucide-LICENSE.txt
  "circle-play": '<path d="M9 9.003a1 1 0 0 1 1.517-.859l4.997 2.997a1 1 0 0 1 0 1.718l-4.997 2.997A1 1 0 0 1 9 14.996z" /><circle cx="12" cy="12" r="10" />',
  "user-round": '<circle cx="12" cy="8" r="5" /><path d="M20 21a8 8 0 0 0-16 0" />',
  "box": '<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z" /><path d="m3.3 7 8.7 5 8.7-5" /><path d="M12 22V12" />',
  northeast: '<path d="M7 17 17 7M7 7h10v10"/>',
  download: '<path d="M12 3v12m-4-4 4 4 4-4M5 16v4h14v-4"/>',
  code: '<path d="m8 6-6 6 6 6m8-12 6 6-6 6m-3-15-2 18"/>',
  shield: '<path d="M12 3 4 6v6c0 4 8 9 8 9s8-5 8-9V6l-8-3Z"/><path d="m8.5 11.5 2.5 2.5 5-5"/>',
  check: '<path d="m5 12 4 4L19 6"/>',
  copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V4a1 1 0 0 0-1-1H4a1 1 0 0 0-1 1v11a1 1 0 0 0 1 1h4"/>',
  file: '<path d="M6 3h8l4 4v14H6V3Zm8 0v5h4M9 12h6m-6 4h6"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c5 5 5 13 0 18-5-5-5-13 0-18Z"/>',
  apple: '<path d="M15.8 4c.8-1 1-2 .9-3-1 .1-2.2.7-2.9 1.5-.6.7-1.2 1.8-1 2.9 1 .1 2.2-.5 3-1.4Zm3 8c0-2 1.6-3 1.7-3.1-1-1.5-2.6-1.8-3.2-1.8-1.4-.2-2.7.8-3.4.8-.7 0-1.8-.8-3-.8C8.5 7.2 6 9 6 12.5c0 2 1 4.2 2 5.7.9 1.3 1.8 2.7 3.2 2.6 1.3 0 1.7-.9 3.2-.9 1.5 0 1.9.9 3.2.9 1.4 0 2.2-1.3 3-2.6.8-1.1 1.2-2.3 1.3-2.4-.1 0-3.1-1.2-3.1-3.8Z" fill="currentColor" stroke="none" transform="translate(-2 0)"/>',
  windows: '<path d="m3 5 8-1v8H3V5Zm10-1 9-1v9h-9V4ZM3 14h8v8l-8-1v-7Zm10 0h9v9l-9-1v-8Z" fill="currentColor" stroke="none" transform="translate(0 -1) scale(.93)"/>',
  linux: '<path d="M9 10V6a3 3 0 0 1 6 0v4l3 6-2 3H8l-2-3 3-6Z"/><path d="m9 19-3 2H3l3-5m9 3 3 2h3l-3-5m-8-7 2 1 2-1"/><circle cx="11" cy="7" r=".6"/><circle cx="14" cy="7" r=".6"/>',
  github: '<path fill="currentColor" stroke="none" d="M12 .8a11.5 11.5 0 0 0-3.64 22.4c.57.1.78-.25.78-.55v-2.13c-3.2.69-3.87-1.35-3.87-1.35-.53-1.33-1.28-1.68-1.28-1.68-1.04-.72.08-.7.08-.7 1.15.09 1.76 1.19 1.76 1.19 1.03 1.76 2.69 1.25 3.35.95.1-.75.4-1.25.73-1.54-2.55-.29-5.24-1.28-5.24-5.69 0-1.26.45-2.28 1.19-3.09-.12-.3-.52-1.47.11-3.06 0 0 .97-.31 3.17 1.18a11 11 0 0 1 5.76 0c2.2-1.49 3.16-1.18 3.16-1.18.63 1.59.24 2.76.12 3.06a4.45 4.45 0 0 1 1.18 3.09c0 4.42-2.69 5.39-5.25 5.68.41.36.78 1.06.78 2.14v3.13c0 .3.2.66.79.55A11.5 11.5 0 0 0 12 .8Z"/>',
  chevron: '<path d="m9 6 6 6-6 6"/>',
  menu: '<path d="M3 6h18M3 12h18M3 18h18"/>',
  close: '<path d="m5 5 14 14M5 19 19 5"/>',
  team: '<circle cx="9" cy="8" r="4"/><path d="M2 20v-1a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v1M16 4a4 4 0 0 1 0 8m2 2a5 5 0 0 1 4 5v1"/>',
  model: '<path d="m12 2 10 5-10 5L2 7l10-5ZM2 12l10 5 10-5M2 17l10 5 10-5"/>',
  terminal: '<rect x="2.5" y="4" width="19" height="16" rx="3"/><path d="m7 9 3 3-3 3m6 0h4"/>',
  search: '<circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/>',
  up: '<path d="M12 20V4m-7 7 7-7 7 7"/>',
};

export const icon = name => `<svg class="icon icon-${name}" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths[name]}</svg>`;
