interface AuthResponse {
  authenticated: boolean;
  username?: string;
  error?: string;
}

type VerifyResponse = AuthResponse;

/** Reads the auth API's JSON body, keeping only the fields it is documented to send. */
function authResponse(body: unknown): AuthResponse {
  if (typeof body !== 'object' || body === null)
    return { authenticated: false, error: 'Unexpected response from server.' };
  const field = (key: string): unknown => Reflect.get(body, key);
  const username = field('username');
  const error = field('error');
  return {
    authenticated: field('authenticated') === true,
    ...(typeof username === 'string' ? { username } : {}),
    ...(typeof error === 'string' ? { error } : {}),
  };
}

const AUTH_TOKEN_KEY = 'auth_token';
const AUTH_USERNAME_KEY = 'auth_username';

export const AuthService = {
  getUsername(): string | null {
    if (typeof window === 'undefined') return null;
    return localStorage.getItem(AUTH_USERNAME_KEY);
  },

  setAuth(username: string): void {
    if (typeof window === 'undefined') return;
    localStorage.setItem(AUTH_USERNAME_KEY, username);
  },

  clearAuth(): void {
    if (typeof window === 'undefined') return;
    localStorage.removeItem(AUTH_TOKEN_KEY);
    localStorage.removeItem(AUTH_USERNAME_KEY);
  },

  async login(username: string, password: string): Promise<AuthResponse> {
    try {
      AuthService.clearAuth();
      const response = await fetch('/api/auth/login', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          username,
          password,
        }),
      });

      const data = authResponse(await response.json());

      if (data.authenticated && data.username) {
        AuthService.setAuth(data.username);
      }

      return data;
    } catch {
      return {
        authenticated: false,
        error: 'Network error. Please try again.',
      };
    }
  },

  async verify(): Promise<VerifyResponse> {
    try {
      const response = await fetch('/api/auth/verify', { cache: 'no-store' });

      const data = authResponse(await response.json());

      if (!data.authenticated) {
        AuthService.clearAuth();
      }

      return data;
    } catch {
      AuthService.clearAuth();
      return { authenticated: false };
    }
  },

  async logout(): Promise<void> {
    await fetch('/api/auth/logout', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
    }).catch(() => undefined);
    AuthService.clearAuth();
    window.location.href = '/login';
  },

  isAuthenticated(): boolean {
    return false;
  },
};

// Server-side authentication check for Astro pages
export async function checkAuth(request: Request): Promise<{ authenticated: boolean; username?: string | undefined }> {
  const cookieHeader = request.headers.get('cookie');

  if (!cookieHeader) {
    return { authenticated: false };
  }

  // Parse cookies to get the token
  const cookies = Object.fromEntries(
    cookieHeader.split('; ').map(cookie => {
      const [key = '', value = ''] = cookie.split('=');
      return [key, decodeURIComponent(value)];
    }),
  );

  const token = cookies.session;

  if (!token) {
    return { authenticated: false };
  }

  try {
    // Verify token with the backend
    const backend = process.env.URL;
    const origin = backend === undefined || backend === '' ? 'http://localhost:8080' : backend;
    const response = await fetch(`${origin}/api/auth/verify`, {
      headers: { Cookie: `session=${encodeURIComponent(token)}` },
    });

    const data = authResponse(await response.json());

    return {
      authenticated: data.authenticated,
      username: data.username,
    };
  } catch {
    return { authenticated: false };
  }
}

/**
 * Signs out from Settings → Account and the phone More page: ends the session, then clears the
 * saved username and token, the shell's cached module settings (SETTINGS_CACHE_KEY in
 * public/ui/shell.js) and recent searches (RECENT_KEY in public/ui/site-search.js; keep both in sync)
 * and goes to /login. Resolves false and keeps everything when
 * the logout request fails (offline, 5xx), since the session cookie would still be valid; a 401
 * means the session had already ended.
 */
export async function signOut(): Promise<boolean> {
  const response = await fetch('/api/auth/logout', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{}',
  }).catch((error: unknown) => {
    console.warn('Sign out request failed.', error);
    return null;
  });
  if (!response?.ok && response?.status !== 401) {
    if (response) console.warn(`Sign out request failed: HTTP ${String(response.status)}`);
    return false;
  }
  try {
    AuthService.clearAuth();
    localStorage.removeItem('career-shell-settings');
    localStorage.removeItem('career-recent-searches');
  } catch {
    // Storage blocked: the logout request already ended the session.
  }
  window.location.href = '/login';
  return true;
}
