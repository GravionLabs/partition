import { Injectable } from '@angular/core';
import { AbstractSecurityStorage } from 'angular-auth-oidc-client';

/**
 * What has to survive the redirect to the identity provider and back: the secrets of one sign-in
 * attempt, worthless once the code is exchanged. No token is among them.
 */
const kept = ['codeVerifier', 'authStateControl', 'authNonce', 'storageCodeFlowInProgress'];

/**
 * The storage of angular-auth-oidc-client. Everything, tokens too, lives in memory; only the names
 * of `kept` are also in the session storage of the tab.
 */
@Injectable()
export class TabStorage implements AbstractSecurityStorage {
  private readonly memory = new Map<string, string>();

  read(key: string): string | null {
    return this.memory.get(key) ?? window.sessionStorage.getItem(key);
  }

  write(key: string, value: string): void {
    this.memory.set(key, value);
    const all = (JSON.parse(value) ?? {}) as Record<string, unknown>;
    const flow = Object.fromEntries(
      kept.filter((name) => all[name] != null).map((name) => [name, all[name]]),
    );
    if (Object.keys(flow).length > 0) {
      window.sessionStorage.setItem(key, JSON.stringify(flow));
    } else {
      window.sessionStorage.removeItem(key);
    }
  }

  remove(key: string): void {
    this.memory.delete(key);
    window.sessionStorage.removeItem(key);
  }

  clear(): void {
    for (const key of [...this.memory.keys()]) {
      this.remove(key);
    }
  }
}
