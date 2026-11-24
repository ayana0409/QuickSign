const BASE64URL_SEGMENT = /^[A-Za-z0-9_-]+$/;

/**
 * Extracts a compact JWS string from raw text or a JSON wrapper ({ "jws": "..." }).
 * Returns null if the input does not resemble a 3-part JWS compact token.
 */
export function extractJwsToken(rawInput: string): string | null {
  const trimmed = rawInput.trim();
  if (!trimmed) {
    return null;
  }

  let candidate = trimmed;

  if (trimmed.startsWith("{")) {
    try {
      const parsed = JSON.parse(trimmed) as { jws?: unknown };
      if (typeof parsed.jws === "string" && parsed.jws.trim() !== "") {
        candidate = parsed.jws.trim();
      } else {
        return null;
      }
    } catch {
      return null;
    }
  }

  const parts = candidate.split(".");
  if (parts.length !== 3) {
    return null;
  }

  const [header, payload, signature] = parts;
  if (
    !BASE64URL_SEGMENT.test(header) ||
    !BASE64URL_SEGMENT.test(payload) ||
    !BASE64URL_SEGMENT.test(signature)
  ) {
    return null;
  }

  return candidate;
}

export interface DecodedJwsPayload {
  rawText: string;
  formattedJson: string | null;
  entries: { key: string; value: string }[] | null;
}

function decodeBase64UrlUtf8(segment: string): string {
  const normalized = segment.replace(/-/g, "+").replace(/_/g, "/");
  const padded = normalized.padEnd(
    normalized.length + ((4 - (normalized.length % 4)) % 4),
    "="
  );

  if (typeof window !== "undefined" && typeof window.atob === "function") {
    const binary = window.atob(padded);
    const bytes = Uint8Array.from(binary, (c) => c.charCodeAt(0));
    return new TextDecoder().decode(bytes);
  }

  return Buffer.from(padded, "base64").toString("utf-8");
}

function formatEntryValue(val: unknown): string {
  if (val === null || val === undefined) {
    return "-";
  }
  if (typeof val === "string" || typeof val === "number" || typeof val === "boolean") {
    return String(val);
  }
  try {
    return JSON.stringify(val);
  } catch {
    return String(val);
  }
}

/**
 * Decodes the Base64URL payload segment of a verified JWS compact token into UTF-8 text
 * and structured key-value entries when the payload is a JSON object.
 */
export function decodeJwsPayload(rawInput: string): DecodedJwsPayload | null {
  const token = extractJwsToken(rawInput);
  if (!token) {
    return null;
  }

  const parts = token.split(".");
  try {
    const rawText = decodeBase64UrlUtf8(parts[1]);
    if (!rawText.trim()) {
      return null;
    }

    try {
      const parsed = JSON.parse(rawText) as unknown;
      const formattedJson = JSON.stringify(parsed, null, 2);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        const entries = Object.entries(parsed as Record<string, unknown>).map(
          ([key, value]) => ({
            key,
            value: formatEntryValue(value),
          })
        );
        return {
          rawText,
          formattedJson,
          entries: entries.length > 0 ? entries : null,
        };
      }
      return { rawText, formattedJson, entries: null };
    } catch {
      return { rawText, formattedJson: null, entries: null };
    }
  } catch {
    return null;
  }
}
