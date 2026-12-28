import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { HxField, HxInput, HxList, HxListRow, HxTag } from '@gravionlabs/helix-ui';
import type { ReadPrompt } from '../data/read-prompts';
import { sources } from './prompt-texts';

/** The prompts by name, those of the roles and the texts the flow adds; a row opens its prompt. */
@Component({
  selector: 'app-prompt-list',
  imports: [HxField, HxInput, HxList, HxListRow, HxTag, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
    }
    h3 {
      margin: var(--h-space-4) 0 var(--h-space-2);
      font-size: var(--h-font-size-md);
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li + li {
      margin-top: var(--h-space-1);
    }
    a {
      display: block;
      text-decoration: none;
      overflow-wrap: anywhere;
    }
    .more {
      display: block;
      font-size: var(--h-font-size-sm);
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <hx-field>
      <input
        hx-input
        fluid
        size="small"
        type="search"
        name="prompt-filter"
        placeholder="Filter by name"
        aria-label="Filter the prompts by name"
        [value]="filter()"
        (input)="filter.set($any($event.target).value)"
      />
    </hx-field>
    @for (group of groups(); track group.title) {
      <h3>{{ group.title }}</h3>
      <hx-list [attr.aria-label]="group.title">
        <ul>
          @for (p of group.prompts; track p.role) {
            <li>
              <a
                hx-list-row
                [routerLink]="['/settings/prompts', p.role]"
                [attr.data-prompt]="p.role"
                [current]="p.role === selected() ? 'page' : false"
              >
                <strong>{{ p.role }}</strong
                >&ngsp;
                @if (p.part; as part) {
                  <span class="more">{{ part.roles.join(', ') }}: {{ part.when }}</span
                  >&ngsp;
                  @if (part.yields) {
                    <span class="more">In force: the text of {{ part.replaces }}</span>
                  }
                }
                @if (p.source !== 'default') {
                  <span class="more">
                    <hx-tag
                      severity="secondary"
                      [icon]="p.source === 'stored' ? 'pi pi-pencil' : 'pi pi-file'"
                      [value]="sources[p.source]"
                    />
                    @if (p.default_changed) {
                      the built-in text changed since
                    }
                  </span>
                }
              </a>
            </li>
          }
        </ul>
      </hx-list>
    }
    <p role="status">{{ groups().length ? '' : 'No prompt has such a name.' }}</p>
  `,
})
export class PromptList {
  readonly prompts = input.required<ReadPrompt[]>();
  readonly selected = input.required<string>();

  protected readonly sources = sources;
  protected readonly filter = signal('');
  protected readonly groups = computed(() => {
    const part = this.filter().trim().toLowerCase();
    const found = this.prompts().filter((p) => p.role.toLowerCase().includes(part));
    return [
      { title: 'Roles', prompts: found.filter((p) => !p.part) },
      { title: 'Texts the flow adds', prompts: found.filter((p) => p.part) },
    ].filter((group) => group.prompts.length);
  });
}
