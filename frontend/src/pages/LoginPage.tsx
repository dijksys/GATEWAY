import { useCallback, useEffect, useState } from "react";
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
import type { OtpStatus } from "../components/OtpInput";
import { TurnstileWidget } from "../components/TurnstileWidget";
import { useAuth } from "../context/AuthContext";
import { api, ApiError } from "../lib/api";

type Step = "email" | "otp";

// 65 ms de stagger * 5 + 420 ms de animacion = 745 ms; se redondea a 800 ms.
const SUCCESS_ANIMATION_MS = 800;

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
  const [otpStatus, setOtpStatus] = useState<OtpStatus>("idle");
  const [verifyError, setVerifyError] = useState<string | null>(null);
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
      const response = await api.requestLoginOtp({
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
      setOtpStatus("idle");
      setVerifyError(null);
      setNotice("Te enviamos un código de 6 dígitos a tu correo.");
    }
  };

  const verifyBusy = otpStatus === "verifying" || otpStatus === "success";

  const handleResend = async () => {
    if (cooldown > 0 || loading || !turnstileToken || verifyBusy) return;
    setLoading(true);
    const ok = await requestCode(turnstileToken);
    setLoading(false);
    if (ok) {
      setCode("");
      setOtpStatus("idle");
      setVerifyError(null);
      setNotice("Te enviamos un nuevo código.");
    }
  };

  const handleCodeChange = (value: string) => {
    setCode(value);
    if (otpStatus === "error") setOtpStatus("idle");
    if (verifyError) setVerifyError(null);
    if (error) setError(null);
  };

  const handleVerifyOtp = async (submittedCode: string) => {
    if (otpStatus === "verifying" || otpStatus === "success") return;
    setError(null);
    setNotice(null);
    setVerifyError(null);
    setOtpStatus("verifying");
    try {
      await api.verifyLoginOtp({
        email: email.trim(),
        code: submittedCode,
        remember_me: remember,
      });
      setOtpStatus("success");
      // Deja que las 6 casillas brinquen en cascada antes de refrescar la sesión y navegar.
      await new Promise((resolve) => window.setTimeout(resolve, SUCCESS_ANIMATION_MS));
      await refresh();
      navigate("/continue", { replace: true });
    } catch (err) {
      setVerifyError(errorMessage(err));
      setOtpStatus("error");
      resetTurnstile();
    }
  };

  const handleChangeEmail = () => {
    setStep("email");
    setCode("");
    setRemember(false);
    setError(null);
    setNotice(null);
    setVerifyError(null);
    setOtpStatus("idle");
    setCooldown(0);
    resetTurnstile();
  };

  return (
    <AuthLayout
      icon={<Mail className="h-5 w-5" />}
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

          <TurnstileWidget
            action="login"
            onVerify={setTurnstileToken}
            onExpire={clearTurnstile}
            onError={clearTurnstile}
            resetKey={turnstileResetKey}
          />

          <button
            type="submit"
            className={primaryButtonClass}
            disabled={loading || email.trim() === "" || !turnstileToken}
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
        <div className="space-y-5">
          {error ? <FormAlert>{error}</FormAlert> : null}
          {notice && !error ? <FormAlert tone="success">{notice}</FormAlert> : null}

          <OtpInput
            value={code}
            onChange={handleCodeChange}
            onComplete={handleVerifyOtp}
            status={otpStatus}
            autoFocus
          />

          <label className="flex items-center justify-center gap-2.5 text-sm text-zinc-600">
            <input
              type="checkbox"
              checked={remember}
              onChange={(event) => setRemember(event.target.checked)}
              disabled={verifyBusy}
              className="size-4 rounded border-zinc-300 accent-green-600 disabled:cursor-not-allowed"
            />
            Recordarme en este dispositivo
          </label>

          <div className="min-h-5 text-center text-sm" aria-live="polite">
            {otpStatus === "verifying" ? (
              <span className="inline-flex items-center gap-2 font-medium text-green-700">
                <Loader2 className="size-4 animate-spin text-green-600" />
                Verificando código...
              </span>
            ) : null}
            {otpStatus === "success" ? (
              <span className="font-medium text-green-700">Código verificado</span>
            ) : null}
            {otpStatus === "error" ? (
              <span role="alert" className="font-medium text-red-600">
                {verifyError ?? "Código incorrecto o expirado"}
              </span>
            ) : null}
          </div>

          <div className="flex flex-col items-center gap-2 text-sm">
            <TurnstileWidget
              action="login"
              appearance="interaction-only"
              onVerify={setTurnstileToken}
              onExpire={clearTurnstile}
              onError={clearTurnstile}
              resetKey={turnstileResetKey}
            />
            <button
              type="button"
              onClick={handleResend}
              disabled={loading || cooldown > 0 || !turnstileToken || verifyBusy}
              className="font-medium text-zinc-900 hover:underline disabled:cursor-not-allowed disabled:text-zinc-400 disabled:no-underline"
            >
              {cooldown > 0 ? `Reenviar código en ${cooldown}s` : "Reenviar código"}
            </button>
            <button
              type="button"
              onClick={handleChangeEmail}
              disabled={loading || verifyBusy}
              className="text-zinc-500 hover:text-zinc-900 hover:underline disabled:opacity-60"
            >
              Usar otro correo
            </button>
          </div>
        </div>
      )}
    </AuthLayout>
  );
}
