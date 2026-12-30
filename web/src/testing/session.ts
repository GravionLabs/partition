import { signal } from '@angular/core';
import { Renewal, Session, Start } from '../app/auth/session';

export class FakeSession extends Session {
  readonly name = signal('Alice Doe');
  starts: Start = 'signedIn';
  renewal: Renewal = 'renewed';
  access = 'access-1';
  renewals = 0;
  signIns = 0;
  /** Whether the sign-in can leave for the provider. */
  reachable = true;
  signOuts = 0;
  start = async () => this.starts;
  signIn = async () => {
    this.signIns++;
    return this.reachable;
  };
  signOut = () => void this.signOuts++;
  token = async () => this.access;
  renew = async () => {
    this.renewals++;
    if (this.renewal === 'renewed') {
      this.access = `access-${this.renewals + 1}`;
    }
    return this.renewal;
  };
}
