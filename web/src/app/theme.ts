import type { HxThemeOptions } from '@gravionlabs/helix-ui';

/**
 * The scale of berry, the color of the icon; 600 is the brand color. Helix takes 600 to 800 in light
 * and the lighter 200 to 400 in dark, so that text stays readable in both.
 */
export const berry = {
  50: '#fcf2f7',
  100: '#f9e3ee',
  200: '#f5cade',
  300: '#eea9ca',
  400: '#e58ab8',
  500: '#c23d7c',
  600: '#8f1d55',
  700: '#7a1848',
  800: '#63143b',
  900: '#4b0f2d',
  950: '#3d0a2b',
};

export const themeOptions: HxThemeOptions = {
  storageKey: 'partition-theme',
  // It takes the name of the default preset of Helix: a browser that saved that name gets berry too.
  presets: { helix: { primary: berry, surface: null, density: 'comfortable' } },
};
