import { useEffect, useRef, useState } from "react";

const SCRIPT_SRC = "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit";
const DEFAULT_SITE_KEY = "1x00000000000000000000AA";

export type TurnstileAction = "login" | "register" | "login_verify" | "register_verify";

interface TurnstileRenderOptions {
  sitekey: string;
  action?: string;
  theme?: "light" | "dark" | "auto";
  language?: string;
  size?: "normal" | "compact" | "flexible";
  callback?: (token: string) => void;
  "expired-callback"?: () => void;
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

// Carga el script oficial una sola vez (idempotente entre navegaciones y montajes).
function loadTurnstileScript(): Promise<void> {
  if (typeof window === "undefined") return Promise.resolve();
  if (window.turnstile?.render) return Promise.resolve();
  if (window.__turnstileLoader) return window.__turnstileLoader;

  window.__turnstileLoader = new Promise<void>((resolve, reject) => {
    const finish = () => {
      if (window.turnstile?.render) resolve();
      else reject(new Error("Turnstile no está disponible"));
    };

    const existing = document.querySelector<HTMLScriptElement>(`script[src="${SCRIPT_SRC}"]`);
    if (existing) {
      if (existing.dataset.loaded === "true") {
        finish();
        return;
      }
      existing.addEventListener("load", finish, { once: true });
      existing.addEventListener("error", () => reject(new Error("No se pudo cargar Turnstile")), {
        once: true,
      });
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

export interface TurnstileWidgetProps {
  action: TurnstileAction;
  onVerify: (token: string) => void;
  onExpire: () => void;
  onError?: () => void;
  /** Al cambiar, desmonta el widget y renderiza uno nuevo (tokens de un solo uso). */
  resetKey?: number;
  className?: string;
}

export function TurnstileWidget({
  action,
  onVerify,
  onExpire,
  onError,
  resetKey = 0,
  className = "",
}: TurnstileWidgetProps) {
  const siteKey = import.meta.env.VITE_TURNSTILE_SITE_KEY || DEFAULT_SITE_KEY;
  const containerRef = useRef<HTMLDivElement | null>(null);
  const widgetIdRef = useRef<string | null>(null);
  const onVerifyRef = useRef(onVerify);
  const onExpireRef = useRef(onExpire);
  const onErrorRef = useRef(onError);
  const [scriptError, setScriptError] = useState(false);

  // Callbacks siempre frescos: el efecto de render no depende de ellos y el widget no se reinicia.
  useEffect(() => {
    onVerifyRef.current = onVerify;
    onExpireRef.current = onExpire;
    onErrorRef.current = onError;
  });

  useEffect(() => {
    let cancelled = false;

    loadTurnstileScript()
      .then(() => {
        if (cancelled || !containerRef.current || !window.turnstile?.render) return;

        // Idempotencia: si quedaba un widget vivo, se elimina antes de renderizar el nuevo.
        if (widgetIdRef.current !== null) {
          try {
            window.turnstile.remove(widgetIdRef.current);
          } catch {
            // El widget ya no existía.
          }
          widgetIdRef.current = null;
        }
        containerRef.current.innerHTML = "";

        try {
          widgetIdRef.current = window.turnstile.render(containerRef.current, {
            sitekey: siteKey,
            action,
            theme: "light",
            language: "es",
            size: "normal",
            callback: (token) => onVerifyRef.current(token),
            "expired-callback": () => onExpireRef.current(),
            "error-callback": () => {
              onErrorRef.current?.();
              return true;
            },
          });
          setScriptError(false);
        } catch {
          setScriptError(true);
        }
      })
      .catch(() => {
        if (!cancelled) setScriptError(true);
      });

    return () => {
      cancelled = true;
      if (widgetIdRef.current !== null && window.turnstile) {
        try {
          window.turnstile.remove(widgetIdRef.current);
        } catch {
          // El widget ya no existía.
        }
        widgetIdRef.current = null;
      }
      if (containerRef.current) containerRef.current.innerHTML = "";
    };
  }, [siteKey, action, resetKey]);

  return (
    <div className={className} data-turnstile-action={action}>
      <div className="flex w-full justify-center overflow-hidden">
        <div
          ref={containerRef}
          className="min-h-[65px] w-[300px] max-w-full flex items-center justify-center"
        />
      </div>
      {scriptError ? (
        <p role="alert" className="mt-2 text-center text-xs text-red-600">
          No se pudo cargar la verificación de seguridad. Revisa tu conexión e inténtalo de nuevo.
        </p>
      ) : null}
    </div>
  );
}
