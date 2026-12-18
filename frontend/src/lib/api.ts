const API_BASE = "/api/v1";

export interface User {
  id: string;
  email: string;
  full_name: string;
  created_at: string;
}

export interface OtpRequestResponse {
  message: string;
  expires_in: number;
  resend_after: number;
}

export interface AuthResponse {
  user: User;
}

export interface MessageResponse {
  message: string;
}

export interface AuthProviders {
  google: boolean;
}

/** Inicio del flujo OAuth server-side: navegación de página completa, no fetch. */
export const GOOGLE_AUTH_START_URL = "/api/v1/auth/google/start";

const OAUTH_ERROR_MESSAGES: Record<string, string> = {
  google_oauth_cancelled:
    "Se canceló el acceso con Google. Puedes intentarlo de nuevo o usar un código por correo.",
  google_oauth_failed: "No se pudo completar el acceso con Google. Inténtalo de nuevo.",
  google_oauth_not_configured: "El acceso con Google no está disponible en este momento.",
  google_oauth_account_exists:
    "Este correo ya tiene una cuenta registrada mediante código de acceso. Inicia sesión con tu código enviado por correo electrónico. Google no está vinculado a esta cuenta.",
};

/** Devuelve el mensaje en español solo para códigos OAuth de la lista blanca. */
export function googleAuthErrorMessage(code: string | null): string | null {
  if (!code) return null;
  return OAUTH_ERROR_MESSAGES[code] ?? null;
}

interface ErrorBody {
  code: string;
  message: string;
}

interface Envelope<T> {
  data: T | null;
  error: ErrorBody | null;
  meta?: Record<string, unknown>;
}

export class ApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly retryAfter?: number;

  constructor(message: string, code: string, status: number, retryAfter?: number) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
    this.retryAfter = retryAfter;
  }
}

async function request<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`${API_BASE}${path}`, {
      method,
      credentials: "include",
      headers: {
        Accept: "application/json",
        ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError("No se pudo conectar con el servidor. Intenta de nuevo.", "network_error", 0);
  }

  let payload: Envelope<T> | null = null;
  try {
    payload = (await response.json()) as Envelope<T>;
  } catch {
    payload = null;
  }

  if (!response.ok || !payload || payload.error) {
    const retryAfterRaw = payload?.meta?.retry_after;
    const retryAfter = typeof retryAfterRaw === "number" ? retryAfterRaw : undefined;
    throw new ApiError(
      payload?.error?.message ?? "Ocurrió un error inesperado. Intenta de nuevo.",
      payload?.error?.code ?? "unknown_error",
      response.status,
      retryAfter,
    );
  }

  return payload.data as T;
}

export const api = {
  requestRegisterOtp(input: { full_name: string; email: string; turnstile_token: string }) {
    return request<OtpRequestResponse>("/auth/register/request-otp", "POST", input);
  },
  verifyRegisterOtp(input: {
    full_name: string;
    email: string;
    code: string;
    remember_me: boolean;
    turnstile_token: string;
  }) {
    return request<AuthResponse>("/auth/register/verify-otp", "POST", {
      full_name: input.full_name,
      email: input.email,
      code: input.code,
      remember_me: Boolean(input.remember_me),
      turnstile_token: input.turnstile_token,
    });
  },
  requestLoginOtp(input: { email: string; turnstile_token: string }) {
    return request<OtpRequestResponse>("/auth/login/request-otp", "POST", input);
  },
  verifyLoginOtp(input: {
    email: string;
    code: string;
    remember_me: boolean;
    turnstile_token: string;
  }) {
    return request<AuthResponse>("/auth/login/verify-otp", "POST", {
      email: input.email,
      code: input.code,
      remember_me: Boolean(input.remember_me),
      turnstile_token: input.turnstile_token,
    });
  },
  providers() {
    return request<AuthProviders>("/auth/providers");
  },
  me() {
    return request<AuthResponse>("/auth/me");
  },
  logout() {
    return request<MessageResponse>("/auth/logout", "POST");
  },
};
