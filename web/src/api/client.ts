// HTTP client with identity-provider JWT authentication
import { PATHS } from '../routes/paths';

type TokenGetter = () => Promise<string | null>;
type OrgIdGetter = () => string | null;

let _getToken: TokenGetter = async () => null;
let _getOrgId: OrgIdGetter = () => null;

export function setTokenGetter(getter: TokenGetter) {
  _getToken = getter;
}

export function getToken(): Promise<string | null> {
  return _getToken();
}

export function setOrgIdGetter(getter: OrgIdGetter) {
  _getOrgId = getter;
}

export function getOrgId(): string | null {
  return _getOrgId();
}

class APIClient {
  private baseURL = '/v1';

  private async fetchWithToken(
    endpoint: string,
    options: RequestInit | undefined,
    token: string | null,
  ): Promise<Response> {
    const orgId = _getOrgId();
    const headers: HeadersInit = {
      'Content-Type': 'application/json',
      ...(token && { Authorization: `Bearer ${token}` }),
      ...(orgId && { 'wolveflow-x-org-id': orgId }),
      ...options?.headers,
    };

    return fetch(`${this.baseURL}${endpoint}`, {
      ...options,
      headers,
    });
  }

  private async request<T>(
    endpoint: string,
    options?: RequestInit
  ): Promise<T> {
    const token = await _getToken();
    let response = await this.fetchWithToken(endpoint, options, token);

    // Token initialization can lag the first authenticated app render slightly.
    // Retry once with a freshly fetched token before surfacing auth errors.
    if (response.status === 401) {
      const refreshedToken = await _getToken();
      if (refreshedToken && refreshedToken !== token) {
        response = await this.fetchWithToken(endpoint, options, refreshedToken);
      }
    }

    // Handle 401 - redirect to sign-in
    if (response.status === 401) {
      window.location.href = PATHS.SIGN_IN;
      throw new Error('Unauthorized');
    }

    if (!response.ok) {
      const error = await response.json().catch(() => ({
        error: response.statusText,
      }));
      throw new Error(error.message || error.error || 'Request failed');
    }

    return response.json();
  }

  async get<T>(endpoint: string): Promise<T> {
    return this.request<T>(endpoint, { method: 'GET' });
  }

  async post<T>(endpoint: string, data?: any): Promise<T> {
    return this.request<T>(endpoint, {
      method: 'POST',
      body: data ? JSON.stringify(data) : undefined,
    });
  }

  async put<T>(endpoint: string, data?: any): Promise<T> {
    return this.request<T>(endpoint, {
      method: 'PUT',
      body: data ? JSON.stringify(data) : undefined,
    });
  }

  async delete<T>(endpoint: string): Promise<T> {
    return this.request<T>(endpoint, { method: 'DELETE' });
  }
}

export const apiClient = new APIClient();
