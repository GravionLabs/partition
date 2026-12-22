import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  TemplateRef,
  viewChild,
} from '@angular/core';
import {
  HelixAppLayout,
  type HelixNavGroup,
  type HelixTopbarActionConfig,
  LayoutStore,
} from '@gravionlabs/helix-shell';

/** The frame: navigation, top bar, status bar. The pages render in its router outlet. */
@Component({
  selector: 'app-root',
  imports: [HelixAppLayout],
  changeDetection: ChangeDetectionStrategy.OnPush,
  // The dark mode button is our own: the one of helix-shell has static style attributes,
  // which the content security policy of internal/web blocks.
  template: `
    <ng-template #darkMode>
      <button
        type="button"
        class="layout-topbar-action"
        aria-label="Dark mode"
        [attr.aria-pressed]="store.isDarkTheme()"
        (click)="store.toggleDarkMode()"
      >
        <i class="pi" [class]="store.isDarkTheme() ? 'pi-moon' : 'pi-sun'" aria-hidden="true"></i>
      </button>
    </ng-template>
    <helix-app-layout
      appTitle="partition"
      brandIcon="favicon.svg"
      statusBarBrand="partition"
      [navGroups]="navGroups"
      [topbarActions]="topbarActions()"
    />
  `,
})
export class App {
  protected readonly store = inject(LayoutStore);
  private readonly darkMode = viewChild.required<TemplateRef<unknown>>('darkMode');
  protected readonly navGroups: HelixNavGroup[] = [
    { items: [{ label: 'Control room', icon: 'pi pi-home', routerLink: '/' }] },
  ];
  protected readonly topbarActions = computed<HelixTopbarActionConfig[]>(() => [
    { action: { id: 'darkMode', template: this.darkMode() } },
  ]);
}
