import { config } from '@/shared/config';
import { getSessionId, rememberSessionId } from '@/shared/session';

export const SESSION_HEADER = 'X-Session-ID';

export type FieldError = { field: string; message: string };

/** RFC 9457 problem details, as returned by the service. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly title: string,
    readonly detail?: string,
    readonly fields: FieldError[] = [],
  ) {
    super(detail || title);
    this.name = 'ApiError';
  }

  static async fromResponse(res: Response): Promise<ApiError> {
    try {
      const body = await res.json();
      return new ApiError(res.status, body.title ?? res.statusText, body.detail, body.fields ?? []);
    } catch {
      return new ApiError(res.status, res.statusText);
    }
  }
}

type RequestInitWithParams = RequestInit & { params?: Record<string, unknown> };

async function request<T>(path: string, init: RequestInitWithParams = {}): Promise<T> {
  const { params, ...rest } = init;

  const url = new URL(`${config.apiUrl}${path}`, window.location.origin);
  for (const [key, value] of Object.entries(params ?? {})) {
    if (value !== undefined && value !== null && value !== '') {
      url.searchParams.set(key, String(value));
    }
  }

  const res = await fetch(url, {
    ...rest,
    headers: {
      'Content-Type': 'application/json',
      // Sent on every request, which is what makes the page load itself a
      // recorded event on the server: no explicit "start session" call.
      [SESSION_HEADER]: getSessionId(),
      ...rest.headers,
    },
  });

  // The server echoes the id in force. If it minted a different one — our
  // storage was empty or the value was malformed — adopt it.
  const returned = res.headers.get(SESSION_HEADER);
  if (returned) rememberSessionId(returned);

  if (!res.ok) throw await ApiError.fromResponse(res);
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
}

export const http = {
  get: <T>(path: string, init?: RequestInitWithParams) =>
    request<T>(path, { ...init, method: 'GET' }),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: 'POST', body: JSON.stringify(body) }),
};
