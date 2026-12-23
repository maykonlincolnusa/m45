// OpenID Connect with authorization code + PKCE (S256), as a confidential client. The browser only sees
// the provider's login page and this API's cookie: tokens never reach the browser.
//
// The provider metadata is read through the internal network (OIDC_METADATA_URL) while the issuer is the
// public URL the browser uses (OIDC_ISSUER): the metadata must name exactly that issuer.

import * as client from 'openid-client';
import { createRemoteJWKSet, jwtVerify, type JWTPayload } from 'jose';
import type { Config } from './config.ts';
import { knownRoles, type Role } from './session.ts';

export interface Tokens {
  accessToken: string;
  accessExp: number;
  refreshToken: string;
  refreshExp: number;
  sub: string;
  name: string;
  roles: Role[];
}

export interface Oidc {
  ready(): boolean;
  /** URL of the provider's login page, with state, nonce and PKCE challenge. */
  authorizationUrl(state: string, nonce: string, verifier: string): Promise<string>;
  /** Exchanges the code of the callback URL; checks state, nonce, PKCE and the tokens. */
  callback(currentUrl: URL, state: string, nonce: string, verifier: string): Promise<Tokens>;
  refresh(refreshToken: string): Promise<Tokens>;
  /** Ends the provider session too (single sign-out), then returns to the panel. */
  logoutUrl(): string | undefined;
  revoke(refreshToken: string): Promise<void>;
  /**
   * Token of this API's own service account (client credentials), used only by the TV mode. The account
   * carries a single profile, viewer, which the services accept on three reads and nowhere else
   * (docs/decisoes/0020-modo-tv.md).
   */
  serviceToken(): Promise<string>;
}

interface Logger {
  warn(obj: object, msg: string): void;
  info(obj: object, msg: string): void;
}

export class OidcClient implements Oidc {
  readonly #cfg: Config;
  readonly #log: Logger;
  #config: client.Configuration | undefined;
  #jwks: ReturnType<typeof createRemoteJWKSet> | undefined;
  #loading: Promise<client.Configuration> | undefined;
  #service: { token: string; exp: number } | undefined;
  #serviceLoading: Promise<string> | undefined;

  constructor(cfg: Config, log: Logger) {
    this.#cfg = cfg;
    this.#log = log;
  }

  ready(): boolean {
    return this.#config !== undefined;
  }

  /** Loads the metadata once; a failure is retried on the next call (the provider may still be starting). */
  async #configuration(): Promise<client.Configuration> {
    if (this.#config) {
      return this.#config;
    }
    this.#loading ??= this.#load().finally(() => {
      this.#loading = undefined;
    });
    return this.#loading;
  }

  async #load(): Promise<client.Configuration> {
    const res = await fetch(this.#cfg.oidc.metadataUrl, { signal: AbortSignal.timeout(5000), redirect: 'error' });
    if (!res.ok) {
      throw new Error(`metadados OIDC: HTTP ${res.status}`);
    }
    const metadata = (await res.json()) as client.ServerMetadata;
    if (metadata.issuer !== this.#cfg.oidc.issuer) {
      throw new Error('metadados OIDC: o emissor publicado não é o configurado em OIDC_ISSUER');
    }
    if (!metadata.jwks_uri || !metadata.token_endpoint || !metadata.authorization_endpoint) {
      throw new Error('metadados OIDC incompletos');
    }
    const config = new client.Configuration(
      metadata,
      this.#cfg.oidc.clientId,
      { redirect_uris: [this.redirectUri()], response_types: ['code'] },
      client.ClientSecretPost(this.#cfg.oidc.clientSecret),
    );
    if (this.#cfg.oidc.allowHttp) {
      // Local demonstration only: the provider is reached over plain HTTP inside the container network.
      client.allowInsecureRequests(config);
    }
    this.#jwks = createRemoteJWKSet(new URL(metadata.jwks_uri), { timeoutDuration: 5000, cooldownDuration: 30_000 });
    this.#config = config;
    this.#log.info({ issuer: metadata.issuer }, 'metadados OIDC carregados');
    return config;
  }

  redirectUri(): string {
    return `${this.#cfg.publicUrl}/auth/callback`;
  }

  async authorizationUrl(state: string, nonce: string, verifier: string): Promise<string> {
    const config = await this.#configuration();
    return client
      .buildAuthorizationUrl(config, {
        redirect_uri: this.redirectUri(),
        scope: 'openid',
        state,
        nonce,
        code_challenge: await client.calculatePKCECodeChallenge(verifier),
        code_challenge_method: 'S256',
      })
      .toString();
  }

  async callback(currentUrl: URL, state: string, nonce: string, verifier: string): Promise<Tokens> {
    const config = await this.#configuration();
    const response = await client.authorizationCodeGrant(config, currentUrl, {
      pkceCodeVerifier: verifier,
      expectedState: state,
      expectedNonce: nonce,
      idTokenExpected: true,
    });
    return this.#tokens(response);
  }

  async refresh(refreshToken: string): Promise<Tokens> {
    const config = await this.#configuration();
    return this.#tokens(await client.refreshTokenGrant(config, refreshToken));
  }

  logoutUrl(): string | undefined {
    if (!this.#config) {
      return undefined;
    }
    return client
      .buildEndSessionUrl(this.#config, { client_id: this.#cfg.oidc.clientId, post_logout_redirect_uri: `${this.#cfg.webOrigin}/` })
      .toString();
  }

  async revoke(refreshToken: string): Promise<void> {
    const config = await this.#configuration();
    if (config.serverMetadata().revocation_endpoint) {
      await client.tokenRevocation(config, refreshToken, { token_type_hint: 'refresh_token' });
    }
  }

  /** Cached until 30 s before it expires; concurrent callers share one request to the provider. */
  async serviceToken(): Promise<string> {
    if (this.#service && this.#service.exp - Math.floor(Date.now() / 1000) > 30) {
      return this.#service.token;
    }
    this.#serviceLoading ??= this.#loadServiceToken().finally(() => {
      this.#serviceLoading = undefined;
    });
    return this.#serviceLoading;
  }

  async #loadServiceToken(): Promise<string> {
    const config = await this.#configuration();
    const response = await client.clientCredentialsGrant(config);
    if (!this.#jwks || !response.access_token) {
      throw new Error('o provedor não devolveu o token de serviço');
    }
    const { payload } = await jwtVerify(response.access_token, this.#jwks, {
      issuer: this.#cfg.oidc.issuer,
      audience: this.#cfg.oidc.audience,
      algorithms: ['RS256'],
      requiredClaims: ['sub', 'exp'],
      clockTolerance: 30,
    });
    // A panel profile on this account would let the TV mode act: refuse it instead of using it.
    if (knownRoles((payload as JWTPayload & { roles?: unknown }).roles).length > 0) {
      throw new Error('a conta de serviço do BFF não pode ter perfil do painel');
    }
    this.#service = { token: response.access_token, exp: payload.exp ?? Math.floor(Date.now() / 1000) + 60 };
    return response.access_token;
  }

  /** The access token is checked here as the internal services check it: RS256, issuer, audience, expiry. */
  async #tokens(response: client.TokenEndpointResponse & client.TokenEndpointResponseHelpers): Promise<Tokens> {
    if (!this.#jwks) {
      throw new Error('chaves do provedor ainda não carregadas');
    }
    if (!response.access_token || !response.refresh_token) {
      throw new Error('o provedor não devolveu access token e refresh token');
    }
    const { payload } = await jwtVerify(response.access_token, this.#jwks, {
      issuer: this.#cfg.oidc.issuer,
      audience: this.#cfg.oidc.audience,
      algorithms: ['RS256'],
      requiredClaims: ['sub', 'exp'],
      clockTolerance: 30,
    });
    const now = Math.floor(Date.now() / 1000);
    const refreshIn = Number((response as Record<string, unknown>)['refresh_expires_in']);
    return {
      accessToken: response.access_token,
      accessExp: payload.exp ?? now + (response.expiresIn() ?? 60),
      refreshToken: response.refresh_token,
      refreshExp: now + (Number.isFinite(refreshIn) && refreshIn > 0 ? refreshIn : 1800),
      sub: String(payload.sub),
      name: usernameOf(payload),
      roles: knownRoles((payload as JWTPayload & { roles?: unknown }).roles),
    };
  }
}

function usernameOf(payload: JWTPayload): string {
  const v = (payload as JWTPayload & { preferred_username?: unknown }).preferred_username;
  return typeof v === 'string' && v.length > 0 && v.length <= 128 ? v : String(payload.sub);
}
