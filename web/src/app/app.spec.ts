import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { App } from './app';
import { appConfig } from './app.config';

// jsdom has no matchMedia; the shell and the theme ask it for the width and the color scheme.
function stubMatchMedia(): void {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
}

async function render(path: string): Promise<HTMLElement> {
  TestBed.configureTestingModule({ providers: appConfig.providers });
  const fixture = TestBed.createComponent(App);
  await TestBed.inject(Router).navigateByUrl(path);
  await fixture.whenStable();
  return fixture.nativeElement as HTMLElement;
}

describe('App', () => {
  beforeEach(stubMatchMedia);

  it('shows the frame: navigation, page header and status bar', async () => {
    const element = await render('/');

    expect(element.querySelector('helix-nav-rail')?.textContent).toContain('Control room');
    expect(element.querySelector('helix-page-header h1')?.textContent).toContain('Control room');
    expect(element.querySelector('helix-status-bar')?.textContent).toContain('partition');
  });

  it('shows the icon in the navigation', async () => {
    const element = await render('/');

    expect(element.querySelector('helix-nav-rail img')?.getAttribute('src')).toBe('favicon.svg');
  });

  it('switches between light and dark', async () => {
    const element = await render('/');
    const button = element.querySelector<HTMLButtonElement>('[aria-label="Dark mode"]');
    const dark = () => document.documentElement.classList.contains('app-dark');
    const before = dark();

    button?.click();
    TestBed.tick();

    expect(button).not.toBeNull();
    expect(dark()).toBe(!before);
  });

  it('leads an unknown path to the start page', async () => {
    await render('/no/such/page');

    expect(TestBed.inject(Router).url).toBe('/');
  });
});
