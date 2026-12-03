import { ApiResponse } from '@/types/api.type';
import { getEnv } from '@/config/env';

export function isApiResponse<T>(res: any): res is ApiResponse<T> {
  return typeof res === 'object' && res !== null;
}

const baseUrl = getEnv('VITE_API_BASE_URL');

export interface FetchOptions extends RequestInit {
  headers?: HeadersInit;
  includeAuth?: boolean; // not used
}

/** Absolute or base-relative URL of a hub API endpoint, as used by every request helper. */
export function apiUrl(endpoint: string): string {
  return endpoint.startsWith('http') ? endpoint : `${baseUrl}${endpoint.startsWith('/') ? '' : '/'}${endpoint}`;
}

export async function fetchWithAuth(endpoint: string, options: FetchOptions = {}): Promise<Response> {
  const { includeAuth = true, headers = {}, ...restOptions } = options;

  // Build headers
  const defaultHeaders: HeadersInit = {
    'Content-Type': 'application/json',
  };

  const mergedHeaders = {
    ...defaultHeaders,
    ...headers,
  };

  return fetch(apiUrl(endpoint), {
    ...restOptions,
    credentials: 'include',
    headers: mergedHeaders,
  });
}

export async function get(endpoint: string, options?: FetchOptions): Promise<Response> {
  return fetchWithAuth(endpoint, { ...options, method: 'GET' });
}

export async function post(endpoint: string, body?: any, options?: FetchOptions): Promise<Response> {
  return fetchWithAuth(endpoint, {
    ...options,
    method: 'POST',
    body: body ? JSON.stringify(body) : undefined,
  });
}
