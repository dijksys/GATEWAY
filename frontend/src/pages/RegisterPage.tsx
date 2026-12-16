import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ArrowRight, Loader2, UserPlus } from "lucide-react";
import {
  AuthLayout,
  FormAlert,
  inputClass,
  labelClass,
  primaryButtonClass,
} from "../components/AuthLayout";
import { OtpInput } from "../components/OtpInput";
import { TurnstileWidget } from "../components/TurnstileWidget";
import { useAuth } from "../context/AuthContext";
import { api, ApiError } from "../lib/api";

type Step = "details" | "otp";

function errorMessage(error: unknown): string {
  return error instanceof ApiError
    ? error.message
    : "Ocurrió un error inesperado. Intenta de nuevo.";
}

export default function RegisterPage() {
  const navigate = useNavigate();
  const { refresh } = useAuth();

  const [step, setStep] = useState<Step>("details");
  const [fullName, setFullName] = useState("");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [remember, setRemember] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [cooldown, setCooldown] = useState(0);
  const [turnstileToken, setTurnstileToken] = useState("");
  const [turnstileResetKey, setTurnstileResetKey] = useState(0);

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = window.setTimeout(() => setCooldown((value) => Math.max(0, value - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  const clearTurnstile = useCallback(() => setTurnstileToken(""), []);

  const resetTurnstile = () => {
    setTurnstileToken("");
    setTurnstileResetKey((key) => key + 1);
  };

  const requestCode = async (token: string): Promise<boolean> => {
    setError(null);
    setNotice(null);
    try {
      const response = await api.requestRegisterOtp({
        full_name: fullName.trim(),
        email: email.trim(),
        turnstile_token: token,
      });
      setCooldown(response.resend_after);
      return true;
    } catch (err) {
      setError(errorMessage(err));
      return false;
    } finally {
      // Los tokens de Turnstile son de un solo uso: se descartan y se regenera el challenge.
      resetTurnstile();
    }
  };

  const handleRequestCode = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!turnstileToken) return;
    setLoading(true);
    const ok = await requestCode(turnstileToken);
    setLoading(false);
    if (ok) {
      setStep("otp");
      setCode("");
      setNotice("Te enviamos un código de 6 dígitos a tu correo.");
    }
  };

  const handleResend = async () => {
    if (cooldown > 0 || loading || !turnstileToken) return;
    setLoading(true);
    const ok = await requestCode(turnstileToken);
    setLoading(false);
    if (ok) {
      setCode("");
      setNotice("Te enviamos un nuevo código.");
    }
  };

  const handleVerify = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (code.length !== 6) return;
    setError(null);
    setNotice(null);
    setLoading(true);
    try {
      await api.verifyRegisterOtp({
        full_name: fullName.trim(),
        email: email.trim(),
        code,
        remember_me: remember,
      });
      await refresh();
      navigate("/continue", { replace: true });
    } catch (err) {
      setError(errorMessage(err));
      resetTurnstile();
      setLoading(false);
    }
  };

  const handleChangeDetails = () => {
    setStep("details");
    setCode("");
    setRemember(false);
    setError(null);
    setNotice(null);
    setCooldown(0);
    resetTurnstile();
  };

  return (
    <AuthLayout
      icon={<UserPlus className="h-5 w-5" />}
      title={step === "details" ? "Crea tu cuenta" : "Revisa tu correo"}
      subtitle={
        step === "details" ? (
          "Solo necesitas tu nombre y correo. Te enviaremos un código para verificar la cuenta."
        ) : (
          <>
            Enviamos un código de 6 dígitos a{" "}
            <span className="font-medium text-zinc-700">{email}</span>. Expira en 10 minutos.
          </>
        )
      }
    >
      {step === "details" ? (
        <form onSubmit={handleRequestCode} className="space-y-5" noValidate>
          {error ? <FormAlert>{error}</FormAlert> : null}

          <div>
            <label htmlFor="full_name" className={labelClass}>
              Nombre completo
            </label>
            <input
              id="full_name"
              name="full_name"
              type="text"
              autoComplete="name"
              placeholder="Ana García"
              className={inputClass}
              value={fullName}
              onChange={(event) => setFullName(event.target.value)}
              disabled={loading}
              required
              autoFocus
            />
          </div>

          <div>
            <label htmlFor="email" className={labelClass}>
              Correo electrónico
            </label>
            <input
              id="email"
              name="email"
              type="email"
              autoComplete="email"
              placeholder="tu@correo.com"
              className={inputClass}
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              disabled={loading}
              required
            />
          </div>

          <TurnstileWidget
            action="register"
            onVerify={setTurnstileToken}
            onExpire={clearTurnstile}
            onError={clearTurnstile}
            resetKey={turnstileResetKey}
          />

          <button
            type="submit"
            className={primaryButtonClass}
            disabled={
              loading || fullName.trim() === "" || email.trim() === "" || !turnstileToken
            }
          >
            {loading ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <UserPlus className="size-4" />
            )}
            Continuar
          </button>

          <p className="text-center text-sm text-zinc-500">
            ¿Ya tienes cuenta?{" "}
            <Link to="/login" className="font-medium text-zinc-900 hover:underline">
              Inicia sesión
            </Link>
          </p>
        </form>
      ) : (
        <form onSubmit={handleVerify} className="space-y-5" noValidate>
          {error ? <FormAlert>{error}</FormAlert> : null}
          {notice && !error ? <FormAlert tone="success">{notice}</FormAlert> : null}

          <OtpInput
            value={code}
            onChange={(value) => {
              setCode(value);
              if (error) setError(null);
            }}
            disabled={loading}
            invalid={Boolean(error)}
            autoFocus
          />

          <label className="flex items-center justify-center gap-2.5 text-sm text-zinc-600">
            <input
              type="checkbox"
              checked={remember}
              onChange={(event) => setRemember(event.target.checked)}
              disabled={loading}
              className="size-4 rounded border-zinc-300 accent-zinc-900"
            />
            Recordarme en este dispositivo
          </label>

          <button
            type="submit"
            className={primaryButtonClass}
            disabled={loading || code.length !== 6}
          >
            {loading ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <ArrowRight className="size-4" />
            )}
            Crear cuenta
          </button>

          <TurnstileWidget
            action="register"
            onVerify={setTurnstileToken}
            onExpire={clearTurnstile}
            onError={clearTurnstile}
            resetKey={turnstileResetKey}
          />

          <div className="flex flex-col items-center gap-2 text-sm">
            <button
              type="button"
              onClick={handleResend}
              disabled={loading || cooldown > 0 || !turnstileToken}
              className="font-medium text-zinc-900 hover:underline disabled:cursor-not-allowed disabled:text-zinc-400 disabled:no-underline"
            >
              {cooldown > 0 ? `Reenviar código en ${cooldown}s` : "Reenviar código"}
            </button>
            <button
              type="button"
              onClick={handleChangeDetails}
              disabled={loading}
              className="text-zinc-500 hover:text-zinc-900 hover:underline disabled:opacity-60"
            >
              Cambiar datos
            </button>
          </div>
        </form>
      )}
    </AuthLayout>
  );
}
