import { TestBed } from '@angular/core/testing';
import { HxTheme } from '@gravionlabs/helix-ui';
import { appConfig } from './app.config';
import { berry } from './theme';

type Rgb = number[];

const rgb = (hex: string): Rgb => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));

/** `share` of `over` on top of `under`. */
const mix = (over: string, share: number, under: string): Rgb =>
  rgb(over).map((c, i) => c * share + rgb(under)[i] * (1 - share));

function luminance(color: Rgb): number {
  const [r, g, b] = color.map((c) => {
    const s = c / 255;
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: Rgb, b: Rgb): number {
  const [low, high] = [luminance(a), luminance(b)].sort((x, y) => x - y);
  return (high + 0.05) / (low + 0.05);
}

// The surfaces of tokens.css of Helix that text in the brand color stands on.
const white = '#ffffff';
const darkPanel = '#1b1b1f';
const darkChrome = '#161618';

describe('brand color', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('is #8f1d55', () => {
    expect(berry[600]).toBe('#8f1d55');
  });

  it.each(['nothing', 'the default preset'])('applies when a browser saved %s', (saved) => {
    const value = saved === 'nothing' ? null : JSON.stringify({ preset: 'helix' });
    // jsdom has no localStorage here.
    vi.stubGlobal('localStorage', { getItem: () => value, setItem: () => undefined });
    TestBed.configureTestingModule({ providers: appConfig.providers });

    expect(TestBed.inject(HxTheme).css()).toContain('--h-primary-600:#8f1d55;');
  });

  // Text and background as the tokens of Helix pair the steps of the scale.
  it.each<[string, Rgb, Rgb]>([
    ['light: on the color', rgb(white), rgb(berry[600])],
    ['light: on hover', rgb(white), rgb(berry[700])],
    ['light: on active', rgb(white), rgb(berry[800])],
    ['light: in the color', rgb(berry[600]), rgb(white)],
    ['light: highlight', rgb(berry[700]), rgb(berry[50])],
    ['light: focused highlight', rgb(berry[800]), rgb(berry[100])],
    ['light: active navigation', rgb(berry[600]), mix(berry[600], 0.12, white)],
    ['dark: on the color', rgb(darkChrome), rgb(berry[400])],
    ['dark: on hover', rgb(darkChrome), rgb(berry[300])],
    ['dark: on active', rgb(darkChrome), rgb(berry[200])],
    ['dark: in the color', rgb(berry[400]), rgb(darkPanel)],
    ['dark: tag', rgb(berry[300]), mix(berry[500], 0.16, darkPanel)],
    ['dark: active navigation', rgb(berry[400]), mix(berry[400], 0.12, darkChrome)],
  ])('has a contrast of at least 4.5:1, %s', (_, text, background) => {
    expect(contrast(text, background)).toBeGreaterThanOrEqual(4.5);
  });
});
