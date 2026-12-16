import { useEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";

const SCRIPT_SRC = "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit";
const SITE_KEY = import.meta.env.VITE_TURNSTILE_SITE_KEY || "1x00000000000000000000AA";

interface TurnstileRenderOptions {
  sitekey: string;
  action?: string;
  theme?: "light" | "dark" | "auto";
  language?: string;
  size?: "normal" | "compact" | "flexible";
  appearance?: "always" | "interaction-only";
  callback?: (token: string) => void;
  "expired-callback"?: () => void;
  "timeout-callback"?: () => void;
  "error-callback"?: () => boolean | void;
}

interface TurnstileApi {
  render(container: HTMLElement, options: TurnstileRenderOptions): string;
  reset(widgetId?: string): void;
  remove(widgetId?: string): void;
}

declare global {
  interface Window {
    turnstile?: TurnstileApi;
    __turnstileLoader?: Promise<void>;
  }
}

// Carga el script oficial una sola vez y reutiliza la misma promesa entre montajes.
function loadTurnstile(): Promise<void> {
  if (window.turnstile) return Promise.resolve();
  if (window.__turnstileLoader) return window.__turnstileLoader;

  window.__turnstileLoader = new Promise<void>((resolve, reject) => {
    const finish = () => {
      if (window.turnstile) resolve();
      else reject(new Error("Turnstile no está disponible"));
    };

    const existing = document.querySelector<HTMLScriptElement>(`script[src="${SCRIPT_SRC}"]`);
    if (existing) {
      if (existing.dataset.loaded === "true") {
        finish();
        return;
      }
      existing.addEventListener("load", finish, { once: true });
      existing.addEventListener(
        "error",
        () => reject(new Error("No se pudo cargar Turnstile")),
        { once: true },
      );
      return;
    }

    const script = document.createElement("script");
    script.src = SCRIPT_SRC;
    script.async = true;
    script.defer = true;
    script.addEventListener(
      "load",
      () => {
        script.dataset.loaded = "true";
        finish();
      },
      { once: true },
    );
    script.addEventListener(
      "error",
      () => {
        window.__turnstileLoader = undefined;
        script.remove();
        reject(new Error("No se pudo cargar Turnstile"));
      },
      { once: true },
    );
    document.head.appendChild(script);
  });

  return window.__turnstileLoader;
}

export type TurnstileAction = "login" | "register" | "login_verify" | "register_verify";

export interface TurnstileWidgetProps {
  action: TurnstileAction;
  onVerify: (token: string) => void;
  onExpire: () => void;
  onError?: () => void;
  /** Al cambiar, reinicia el challenge (los tokens son de un solo uso). */
  resetKey?: number;
  /**
   * "always" muestra el widget con su marco; "interaction-only" no ocupa espacio
   * visible y solo aparece si Cloudflare exige interacción (p. ej. para reenviar OTP).
   */
  appearance?: "always" | "interaction-only";
  className?: string;
}

export function TurnstileWidget({
  action,
  onVerify,
  onExpire,
  onError,
  resetKey = 0,
  appearance = "always",
  className = "",
}: TurnstileWidgetProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const widgetIdRef = useRef<string | null>(null);
  const callbacksRef = useRef({ onVerify, onExpire, onError });
  const previousResetKey = useRef(resetKey);
  const [ready, setReady] = useState(false);
  const [scriptError, setScriptError] = useState(false);

  useEffect(() => {
    callbacksRef.current = { onVerify, onExpire, onError };
  }, [onVerify, onExpire, onError]);

  useEffect(() => {
    let cancelled = false;
    setReady(false);
    setScriptError(false);

    loadTurnstile()
      .then(() => {
        if (cancelled || widgetIdRef.current || !containerRef.current || !window.turnstile) return;
        widgetIdRef.current = window.turnstile.render(containerRef.current, {
          sitekey: SITE_KEY,
          action,
          theme: "light",
          language: "es",
          size: "flexible",
          appearance,
          callback: (token) => callbacksRef.current.onVerify(token),
          "expired-callback": () => callbacksRef.current.onExpire(),
          "timeout-callback": () => callbacksRef.current.onExpire(),
          "error-callback": () => {
            callbacksRef.current.onError?.();
            return true;
          },
        });
        setReady(true);
      })
      .catch(() => {
        if (!cancelled) setScriptError(true);
      });

    return () => {
      cancelled = true;
      if (widgetIdRef.current && window.turnstile) {
        try {
          window.turnstile.remove(widgetIdRef.current);
        } catch {
          // El widget ya no existe en el DOM.
        }
      }
      widgetIdRef.current = null;
    };
  }, [action, appearance]);

  useEffect(() => {
    if (previousResetKey.current === resetKey) return;
    previousResetKey.current = resetKey;
    if (widgetIdRef.current && window.turnstile) {
      try {
        window.turnstile.reset(widgetIdRef.current);
      } catch {
        // El widget ya no existe en el DOM.
      }
    }
  }, [resetKey]);

  if (appearance === "interaction-only") {
    return (
      <div className={className} data-turnstile-appearance={appearance}>
        <div className="flex justify-center">
          <div ref={containerRef} className="w-full max-w-[320px]" />
        </div>
        {scriptError ? (
          <p role="alert" className="mt-1 text-center text-xs text-red-600">
            No se pudo cargar la verificación de seguridad. Revisa tu conexión e inténtalo de nuevo.
          </p>
        ) : null}
      </div>
    );
  }

  return (
    <div className={className} data-turnstile-appearance={appearance}>
      <div className="flex justify-center">
        <div className="relative min-h-[65px] w-full max-w-[320px] overflow-hidden rounded-xl border border-zinc-200/80 bg-white">
          {!ready && !scriptError ? (
            <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-2 bg-white text-xs text-zinc-400">
              <Loader2 className="h-4 w-4 animate-spin" />
              Cargando verificación…
            </div>
          ) : null}
          <div ref={containerRef} className="flex min-h-[65px] w-full items-center justify-center" />
        </div>
      </div>
      {scriptError ? (
        <p role="alert" className="mt-2 text-center text-xs text-red-600">
          No se pudo cargar la verificación de seguridad. Revisa tu conexión e inténtalo de nuevo.
        </p>
      ) : null}
    </div>
  );
}
