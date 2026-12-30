import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { RepoName } from './repo-name';

@Component({
  imports: [RepoName],
  template: `<app-repo-name [repo]='repo' />`,
})
class Host {
  repo = '';
}

function render(repo: string): HTMLElement {
  TestBed.configureTestingModule({ imports: [Host] });
  const fixture = TestBed.createComponent(Host);
  fixture.componentInstance.repo = repo;
  fixture.detectChanges();
  return fixture.nativeElement.querySelector('app-repo-name') as HTMLElement;
}

describe('RepoName', () => {
  it('cuts a repository into its owner and its name, which join to the whole', () => {
    const host = render('GravionLabs/delivery-sandbox');

    expect(host.querySelector('.owner')!.textContent).toBe('GravionLabs');
    expect(host.querySelector('.name')!.textContent).toBe('/delivery-sandbox');
    expect(host.textContent).toBe('GravionLabs/delivery-sandbox');
  });

  it('gives the whole repository once to a screen reader and as the title', () => {
    const host = render('acme/field-service-mobile-app');

    expect(host.getAttribute('role')).toBe('group');
    expect(host.getAttribute('aria-label')).toBe('acme/field-service-mobile-app');
    expect(host.getAttribute('title')).toBe('acme/field-service-mobile-app');
  });

  it('keeps a name without a slash whole, with no owner', () => {
    const host = render('sandbox');

    expect(host.querySelector('.owner')!.textContent).toBe('');
    expect(host.querySelector('.name')!.textContent).toBe('sandbox');
  });
});
