import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { HxButton, HxField, HxRadio } from '@gravionlabs/helix-ui';
import { Session } from './auth/session';
import { Me } from './data/me';
import { example } from './room/format';
import { chooseRegion, region, regions } from './room/region';

/** What each role allows, in one line (docs/read.md). */
const roleLines: Record<string, string> = {
  admin: 'Sees what belongs to every user and changes the settings of the instance.',
  operator:
    'Pauses, takes over and gives back what is yours; with the admin role that of every user.',
  prompt_editor: 'Changes the prompts of the roles of the sessions.',
};

/** The panel of the name in the top bar: who is signed in, what they may do and their own choices. */
@Component({
  selector: 'app-account',
  imports: [HxButton, HxField, HxRadio],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: block;
      max-width: min(20rem, 85vw);
      overflow-wrap: anywhere;
    }
    p,
    ul {
      margin: 0 0 var(--h-space-2);
    }
    ul {
      padding: 0;
      list-style: none;
    }
    hx-field {
      margin-bottom: var(--h-space-3);
    }
    label {
      display: flex;
      align-items: flex-start;
      gap: var(--h-space-2);
    }
    .example {
      display: block;
      color: var(--h-text-muted-color);
    }
  `,
  template: `
    <!-- The first focus is on the name: on "Sign out" a second Enter would sign out. -->
    <p tabindex="-1" cdkFocusInitial><strong>{{ session.name() }}</strong></p>
    @if (me.me(); as me) {
      <p>User of partition: {{ me.user }}</p>
      @if (roles().length) {
        <ul>
          @for (role of roles(); track role.name) {
            <li><strong>{{ role.name }}</strong>: {{ role.line }}</li>
          }
        </ul>
      } @else {
        <p>You have no role: you only see what is yours.</p>
      }
    }
    <hx-field label="Regional format" group>
      @for (choice of choices(); track choice.value) {
        <label>
          <input
            hx-radio
            type="radio"
            name="region"
            [value]="choice.value"
            [checked]="region() === choice.value"
            (change)="choose(choice.value)"
          />
          <span>{{ choice.label }}<span class="example">{{ choice.example }}</span></span>
        </label>
      }
    </hx-field>
    <button hx-button type="button" severity="secondary" (click)="session.signOut()">
      Sign out
    </button>
  `,
})
export class Account {
  protected readonly session = inject(Session);
  protected readonly me = inject(Me);
  protected readonly region = region;
  protected readonly choose = chooseRegion;
  /** Each region with what it writes; Automatic with what the browser gives. */
  protected readonly choices = computed(() =>
    regions.map((r) => ({ ...r, example: example(r.value) })),
  );
  /** The roles of the person, as the dispatcher names them. */
  protected readonly roles = computed(() =>
    (this.me.me()?.roles ?? []).map((name) => ({
      name: name.replace('_', ' '),
      line: roleLines[name] ?? '',
    })),
  );
}
