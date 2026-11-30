import { assertSystemOperating } from "@/lib/operating-schedule";
import { isJwtNearExpiry, tokenMemory } from "@/lib/token-memory";
import {
  ApiClientError,
  parseUnifiedErrorResponse,
  type UnifiedApiError,
} from "@/services/http/api-error";

export { ApiClientError, type UnifiedApiError };

const DOTNET_BASE_URL =
  process.env.NEXT_PUBLIC_DOTNET_API_URL ?? "http://localhost:5001/api/v1";

// Single-flight promise anchored to globalThis so Fast Refresh and concurrent requests
// share exactly one /api/auth/refresh network call at a time.
const REFRESH_PROMISE_SYMBOL = Symbol.for("quicksign.activeRefreshPromise");

interface RefreshOptions {
  force?: boolean;
}

function getActiveRefreshPromise(): Promise<string | null> | null {
  return (
    (globalThis as Record<symbol, Promise<string | null> | null | undefined>)[
      REFRESH_PROMISE_SYMBOL
    ] ?? null
  );
}

function setActiveRefreshPromise(promise: Promise<string | null> | null): void {
  (globalThis as Record<symbol, Promise<string | null> | null | undefined>)[
    REFRESH_PROMISE_SYMBOL
  ] = promise;
}

export async function refreshAccessTokenSingleFlight(
  options: RefreshOptions = {}
): Promise<string | null> {
  assertSystemOperating();

  const existing = getActiveRefreshPromise();
  if (existing) {
    return existing;
  }

  const nextPromise = (async () => {
    try {
      const res = await fetch("/api/auth/refresh", {
        method: "POST",
        headers: options.force ? { "Content-Type": "application/json" } : undefined,
        body: options.force ? JSON.stringify({ force: true }) : undefined,
        credentials: "same-origin",
        cache: "no-store",
      });

      if (!res.ok) {
        if (res.status === 401) {
          tokenMemory.clear();
        }
        return null;
      }

      const data = (await res.json()) as { access_token?: string };
      if (!data.access_token) {
        tokenMemory.clear();
        return null;
      }

      tokenMemory.setAccessToken(data.access_token);
      return data.access_token;
    } catch {
      return null;
    } finally {
      setActiveRefreshPromise(null);
    }
  })();

  setActiveRefreshPromise(nextPromise);
  return nextPromise;
}

interface RequestOptions {
  skipAuth?: boolean;
  signal?: AbortSignal;
  _isRetry?: boolean;
}

async function parseErrorResponse(res: Response): Promise<UnifiedApiError> {
  try {
    const json = (await res.json()) as Partial<UnifiedApiError>;
    return {
      errorCode: json.errorCode || "UNKNOWN_ERROR",
      httpStatus: json.httpStatus || res.status,
      timestamp: json.timestamp,
      traceId: json.traceId,
      message: json.message,
      details: json.details,
    };
  } catch {
    return {
      errorCode: "UNKNOWN_ERROR",
      httpStatus: res.status,
    };
  }
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  options: RequestOptions = {}
): Promise<T> {
  assertSystemOperating();

  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };

  if (!options.skipAuth) {
    let token = tokenMemory.getAccessToken();
    // Proactively refresh near-expiry JWTs before dispatching the API request to avoid 401 bursts
    if (!options._isRetry && token && isJwtNearExpiry(token, 30)) {
      token = await refreshAccessTokenSingleFlight({ force: true });
    }
    if (token) {
      headers.Authorization = `Bearer ${token}`;
    }
  }

  let res: Response;
  try {
    res = await fetch(`${DOTNET_BASE_URL}${path}`, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
      cache: "no-store",
      signal: options.signal,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") {
      throw err;
    }
    throw new ApiClientError({
      errorCode: "NETWORK_ERROR",
      httpStatus: 0,
    });
  }

  if (res.status === 401 && !options.skipAuth && !options._isRetry) {
    const newToken = await refreshAccessTokenSingleFlight({ force: true });
    if (newToken) {
      return request<T>(method, path, body, { ...options, _isRetry: true });
    }
  }

  if (!res.ok) {
    const errPayload = await parseUnifiedErrorResponse(res);
    throw new ApiClientError(errPayload);
  }

  const text = await res.text();
  if (!text) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

export const dotnetHttpClient = {
  get: <T>(path: string, options?: RequestOptions) =>
    request<T>("GET", path, undefined, options),
  post: <T>(path: string, body?: unknown, options?: RequestOptions) =>
    request<T>("POST", path, body, options),
  put: <T>(path: string, body?: unknown, options?: RequestOptions) =>
    request<T>("PUT", path, body, options),
  delete: <T>(path: string, options?: RequestOptions) =>
    request<T>("DELETE", path, undefined, options),
};
