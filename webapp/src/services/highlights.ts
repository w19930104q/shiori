import type {
  Highlight,
  HighlightAnchor,
} from '@/utils/archiveHighlights';
import { useAuthStore } from '@/stores/auth';

interface CreateHighlightPayload {
  text: string;
  anchor: HighlightAnchor;
}

interface HighlightStatusPayload {
  id: number;
  status: 'active' | 'invalid';
}

function headers(): HeadersInit {
  const auth = useAuthStore();
  return {
    'Content-Type': 'application/json',
    ...(auth.token
      ? {
          Authorization: `Bearer ${auth.token}`,
        }
      : {}),
  };
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...headers(),
      ...(init?.headers || {}),
    },
  });

  if (!response.ok) {
    let message = response.statusText;
    try {
      const body: { Error?: string; Message?: string } =
        await response.json();
      message = body.Error || body.Message || message;
    } catch {
      // Keep the HTTP status message when the body is not JSON.
    }
    throw new Error(message);
  }

  if (response.status === 204) {
    return undefined as T;
  }
  return response.json() as Promise<T>;
}

export function fetchHighlights(bookmarkId: number): Promise<Highlight[]> {
  return request<Highlight[]>(`/api/v1/bookmarks/${bookmarkId}/highlights`);
}

export function createHighlight(
  bookmarkId: number,
  payload: CreateHighlightPayload
): Promise<Highlight> {
  return request<Highlight>(`/api/v1/bookmarks/${bookmarkId}/highlights`, {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export function deleteHighlight(
  bookmarkId: number,
  highlightId: number
): Promise<void> {
  return request<void>(
    `/api/v1/bookmarks/${bookmarkId}/highlights/${highlightId}`,
    { method: 'DELETE' }
  );
}

export function updateHighlightStatuses(
  bookmarkId: number,
  highlights: HighlightStatusPayload[]
): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>(
    `/api/v1/bookmarks/${bookmarkId}/highlights/status`,
    {
      method: 'PATCH',
      body: JSON.stringify({ highlights }),
    }
  );
}

export function highlightExportUrl(bookmarkId: number): string {
  return `/api/v1/bookmarks/${bookmarkId}/highlights/export`;
}
