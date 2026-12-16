import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ArrowRight, Loader2, Mail } from "lucide-react";
import {
  AuthLayout,
  FormAlert,
  inputClass,
  labelClass,
  primaryButtonClass,
} from "../components/AuthLayout";
import { OtpInput } from "../components/OtpInput";
import { useAuth } from "../context/AuthContext";
import { api, ApiError } from "../lib/api";

type Step = "email" | "otp";

function errorMessage(error: unknown): string {
  return error instanceof ApiError
    ? error.message
    : "Ocurrió un error inesperado. Intenta de nuevo.";
}

export default function LoginPage() {
  const navigate = useNavigate();
  const { refresh } = useAuth();

  const [step, setStep] = useState<Step>("email");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [remember, setRemember] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [cooldown, setCooldown] = useState(0);

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = window.setTimeout(() => setCooldown((value) => Math.max(0, value - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  const requestCode = async (): Promise<boolean> => {
    setError(null);
    setNotice(null);
    try {
      const response = await api.requestLoginOtp({ email: email.trim() });
      setCooldown(response.resend_after);
      return true;
    } catch (err) {
      setError(errorMessage(err));
      return false;
    }
  };

  const handleRequestCode = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setLoading(true);
    const ok = await requestCode();
    setLoading(false);
    if (ok) {
      setStep("otp");
      setCode("");
      setNotice("Te enviamos un código de 6 dígitos a tu correo.");
    }
  };

  const handleResend = async () => {
    if (cooldown > 0 || loading) return;
    setLoading(true);
    const ok = await requestCode();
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
      await api.verifyLoginOtp({ email: email.trim(), code, remember_me: remember });
      await refresh();
      navigate("/continue", { replace: true });
    } catch (err) {
      setError(errorMessage(err));
      setLoading(false);
    }
  };

  const handleChangeEmail = () => {
    setStep("email");
    setCode("");
    setRemember(false);
    setError(null);
    setNotice(null);
    setCooldown(0);
  };

  return (
    <AuthLayout
      icon={<Mail className="size-5" />}
      title={step === "email" ? "Inicia sesión" : "Revisa tu correo"}
      subtitle={
        step === "email" ? (
          "Ingresa tu correo y te enviaremos un código de un solo uso. Sin contraseñas."
        ) : (
          <>
            Enviamos un código de 6 dígitos a{" "}
            <span className="font-medium text-zinc-700">{email}</span>. Expira en 10 minutos.
          </>
        )
      }
    >
      {step === "email" ? (
        <form onSubmit={handleRequestCode} className="space-y-5" noValidate>
          {error ? <FormAlert>{error}</FormAlert> : null}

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
              autoFocus
            />
          </div>

          <button
            type="submit"
            className={primaryButtonClass}
            disabled={loading || email.trim() === ""}
          >
            {loading ? <Loader2 className="size-4 animate-spin" /> : <Mail className="size-4" />}
            Enviar código
            {loading ? null : <ArrowRight className="size-4" />}
          </button>

          <p className="text-center text-sm text-zinc-500">
            ¿No tienes cuenta?{" "}
            <Link to="/register" className="font-medium text-zinc-900 hover:underline">
              Regístrate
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

          <label className="flex items-center gap-2.5 text-sm text-zinc-600">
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
            Verificar e iniciar sesión
          </button>

          <div className="flex flex-col items-center gap-2 text-sm">
            <button
              type="button"
              onClick={handleResend}
              disabled={loading || cooldown > 0}
              className="font-medium text-zinc-900 hover:underline disabled:cursor-not-allowed disabled:text-zinc-400 disabled:no-underline"
            >
              {cooldown > 0 ? `Reenviar código en ${cooldown}s` : "Reenviar código"}
            </button>
            <button
              type="button"
              onClick={handleChangeEmail}
              disabled={loading}
              className="text-zinc-500 hover:text-zinc-900 hover:underline disabled:opacity-60"
            >
              Usar otro correo
            </button>
          </div>
        </form>
      )}
    </AuthLayout>
  );
}
