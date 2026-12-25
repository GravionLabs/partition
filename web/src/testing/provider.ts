import {
  HttpBackend,
  HttpErrorResponse,
  HttpEvent,
  HttpRequest,
  HttpResponse,
} from '@angular/common/http';
import { NEVER, Observable } from 'rxjs';

export const issuer = 'https://idp.example/realms/partition';

const encode = (data: Uint8Array | string) => {
  const bytes = typeof data === 'string' ? new TextEncoder().encode(data) : data;
  return btoa(String.fromCharCode(...bytes))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replace(/=+$/, '');
};

/** A scripted identity provider, and the /config.json of the dispatcher that names it. */
export class Provider implements HttpBackend {
  /** Every request, as `METHOD url`. */
  readonly requests: string[] = [];
  /** The Authorization header of every request that had one. */
  readonly authorizations: string[] = [];
  /** The form of every request for a token. */
  readonly grants: URLSearchParams[] = [];
  /** The next token requests are refused: the session at the provider is over. */
  over = false;
  /** Nothing answers. */
  away = false;
  /** `docs_url` of /config.json; not there while undefined. */
  docsURL?: string;
  /** Requests whose address ends so get no answer at all, neither good nor bad. */
  silent: string | null = null;
  private issued = 0;
  private nonce = '';

  private constructor(
    private readonly key: CryptoKeyPair,
    private readonly jwk: JsonWebKey,
  ) {}

  static async create(): Promise<Provider> {
    const key = await crypto.subtle.generateKey(
      {
        name: 'RSASSA-PKCS1-v1_5',
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: 'SHA-256',
      },
      true,
      ['sign', 'verify'],
    );
    return new Provider(key, await crypto.subtle.exportKey('jwk', key.publicKey));
  }

  /** What the provider does with the authorization request the app sends the browser to. */
  accept(authorize: URL): string {
    this.nonce = authorize.searchParams.get('nonce') ?? '';
    const back = new URL(authorize.searchParams.get('redirect_uri') ?? '');
    back.searchParams.set('code', 'the-code');
    back.searchParams.set('state', authorize.searchParams.get('state') ?? '');
    return back.href;
  }

  handle(request: HttpRequest<unknown>): Observable<HttpEvent<unknown>> {
    this.requests.push(`${request.method} ${request.urlWithParams}`);
    const authorization = request.headers.get('Authorization');
    if (authorization) {
      this.authorizations.push(authorization);
    }
    if (this.silent !== null && request.url.endsWith(this.silent)) {
      return NEVER;
    }
    return new Observable((subscriber) => {
      void this.answer(request).then(({ status, body }) => {
        if (status === 200) {
          subscriber.next(new HttpResponse({ status, body }));
          subscriber.complete();
        } else {
          subscriber.error(new HttpErrorResponse({ status, error: body }));
        }
      });
    });
  }

  private async answer(request: HttpRequest<unknown>) {
    const url = request.url;
    if (this.away) {
      return { status: 502, body: {} };
    }
    if (url === '/config.json') {
      return { status: 200, body: { issuer, client_id: 'partition-web', docs_url: this.docsURL } };
    }
    if (url === `${issuer}/.well-known/openid-configuration`) {
      return {
        status: 200,
        body: {
          issuer,
          authorization_endpoint: `${issuer}/auth`,
          token_endpoint: `${issuer}/token`,
          jwks_uri: `${issuer}/certs`,
          end_session_endpoint: `${issuer}/logout`,
        },
      };
    }
    if (url === `${issuer}/certs`) {
      return { status: 200, body: { keys: [{ ...this.jwk, kid: 'k1', use: 'sig' }] } };
    }
    if (url === `${issuer}/token`) {
      this.grants.push(new URLSearchParams(String(request.serializeBody())));
      if (this.over) {
        return { status: 400, body: { error: 'invalid_grant' } };
      }
      return { status: 200, body: await this.tokens() };
    }
    return { status: 404, body: {} };
  }

  private async tokens() {
    const n = ++this.issued;
    const now = Math.floor(Date.now() / 1000);
    const claims = {
      iss: issuer,
      aud: 'partition-web',
      sub: 'sub-1',
      name: 'Alice Doe',
      iat: now,
      exp: now + 300,
      nonce: this.nonce,
    };
    return {
      access_token: `access-${n}`,
      refresh_token: `refresh-${n}`,
      id_token: await this.sign(claims),
      token_type: 'Bearer',
      expires_in: 300,
    };
  }

  private async sign(claims: object): Promise<string> {
    const head = encode(JSON.stringify({ alg: 'RS256', typ: 'JWT', kid: 'k1' }));
    const body = `${head}.${encode(JSON.stringify(claims))}`;
    const signature = await crypto.subtle.sign(
      'RSASSA-PKCS1-v1_5',
      this.key.privateKey,
      new TextEncoder().encode(body),
    );
    return `${body}.${encode(new Uint8Array(signature))}`;
  }
}
