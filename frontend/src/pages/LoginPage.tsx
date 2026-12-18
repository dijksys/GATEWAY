import { useCallback, useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { ArrowRight, Loader2, Mail } from "lucide-react";
import {
  AuthLayout,
  FormAlert,
  inputClass,
  labelClass,
  primaryButtonClass,
} from "../components/AuthLayout";
import { GoogleAuthButton } from "../components/GoogleAuthButton";
import { OtpInput } from "../components/OtpInput";
import type { OtpStatus } from "../components/OtpInput";
import { TurnstileWidget } from "../components/TurnstileWidget";
import { useAuth } from "../context/AuthContext";
import { api, ApiError, googleAuthErrorMessage } from "../lib/api";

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
  const [searchParams, setSearchParams] = useSearchParams();
  const { refresh } = useAuth();

  const [oauthError, setOauthError] = useState<string | null>(null);
  const [step, setStep] = useState<Step>("email");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [rememberMe, setRememberMe] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [otpStatus, setOtpStatus] = useState<OtpStatus>("idle");
  const [verifyError, setVerifyError] = useState<string | null>(null);
  const [pendingCode, setPendingCode] = useState<string | null>(null);
  const [cooldown, setCooldown] = useState(0);
  // Paso 1 (solicitar OTP): accion "login", token y resetKey propios.
  const [requestToken, setRequestToken] = useState("");
  const [requestResetKey, setRequestResetKey] = useState(0);
  // Paso 2 (verificar OTP): accion "login_verify", token y resetKey propios.
  const [verifyTurnstileToken, setVerifyTurnstileToken] = useState("");
  const [verifyResetKey, setVerifyResetKey] = useState(0);

  // Ref sincronizada con el checkbox: la auto-verificación del OTP siempre envía el valor actual.
  const rememberMeRef = useRef(rememberMe);
  rememberMeRef.current = rememberMe;

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = window.setTimeout(() => setCooldown((value) => Math.max(0, value - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  // Errores OAuth por lista blanca: se muestra el mensaje y se limpia ?error= de la URL.
  useEffect(() => {
    const code = searchParams.get("error");
    if (!code) return;
    const message = googleAuthErrorMessage(code);
    if (message) setOauthError(message);
    const next = new URLSearchParams(searchParams);
    next.delete("error");
    setSearchParams(next, { replace: true });
  }, [searchParams, setSearchParams]);

  const clearRequestToken = useCallback(() => setRequestToken(""), []);
  const clearVerifyTurnstile = useCallback(() => setVerifyTurnstileToken(""), []);

  const resetRequestTurnstile = () => {
    setRequestToken("");
    setRequestResetKey((key) => key + 1);
  };

  const resetVerifyTurnstile = () => {
    setVerifyTurnstileToken("");
    setVerifyResetKey((key) => key + 1);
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
      // Token de un solo uso: si la petición falla se regenera el challenge del Paso 1.
      resetRequestTurnstile();
      return false;
    }
  };

  const handleRequestCode = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!requestToken) return;
    setOauthError(null);
    setLoading(true);
    const ok = await requestCode(requestToken);
    setLoading(false);
    if (ok) {
      setStep("otp");
      setCode("");
      setPendingCode(null);
      setOtpStatus("idle");
      setVerifyError(null);
      setVerifyTurnstileToken("");
      setNotice("Te enviamos un código de 6 dígitos a tu correo.");
    }
  };

  const verifyBusy = otpStatus === "verifying" || otpStatus === "success";
  const awaitingTurnstile = otpStatus === "idle" && pendingCode !== null;
  const hasStatus = otpStatus !== "idle" || awaitingTurnstile;

  const handleResend = async () => {
    if (cooldown > 0 || loading || !verifyTurnstileToken || verifyBusy) return;
    setLoading(true);
    setError(null);
    setNotice(null);
    try {
      // El backend acepta la acción "login_verify" del Paso 2 también para reenviar el OTP.
      const response = await api.requestLoginOtp({
        email: email.trim(),
        turnstile_token: verifyTurnstileToken,
      });
      setCooldown(response.resend_after);
      setCode("");
      setPendingCode(null);
      setOtpStatus("idle");
      setVerifyError(null);
      setNotice("Te enviamos un nuevo código.");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
      // El token del Paso 2 se consumió (o la petición falló): se regenera el challenge.
      resetVerifyTurnstile();
    }
  };

  const handleCodeChange = (value: string) => {
    setCode(value);
    setPendingCode(null);
    if (otpStatus === "error") setOtpStatus("idle");
    if (verifyError) setVerifyError(null);
    if (error) setError(null);
  };

  const handleVerifyOtp = async (submittedCode: string, token: string) => {
    if (otpStatus === "verifying" || otpStatus === "success") return;
    setError(null);
    setNotice(null);
    setVerifyError(null);
    setPendingCode(null);
    setOtpStatus("verifying");
    try {
      await api.verifyLoginOtp({
        email: email.trim(),
        code: submittedCode,
        remember_me: rememberMeRef.current,
        turnstile_token: token,
      });
      setVerifyTurnstileToken("");
      setOtpStatus("success");
      // Deja que las 6 casillas brinquen en cascada antes de refrescar la sesión y navegar.
      await new Promise((resolve) => window.setTimeout(resolve, SUCCESS_ANIMATION_MS));
      await refresh();
      navigate("/continue", { replace: true });
    } catch (err) {
      // Token de un solo uso: se pide uno nuevo para el siguiente intento.
      setVerifyError(errorMessage(err));
      setOtpStatus("error");
      resetVerifyTurnstile();
    }
  };

  const handleOtpComplete = (completedCode: string) => {
    if (otpStatus === "verifying" || otpStatus === "success") return;
    if (verifyTurnstileToken) {
      void handleVerifyOtp(completedCode, verifyTurnstileToken);
    } else {
      // El código ya está completo; se validará solo cuando Turnstile entregue el token.
      setPendingCode(completedCode);
    }
  };

  // Si los 6 dígitos se completaron antes que el token de Turnstile, valida en cuanto llega.
  useEffect(() => {
    if (!pendingCode || !verifyTurnstileToken || otpStatus !== "idle") return;
    const codeToVerify = pendingCode;
    setPendingCode(null);
    void handleVerifyOtp(codeToVerify, verifyTurnstileToken);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingCode, verifyTurnstileToken, otpStatus]);

  const handleChangeEmail = () => {
    setStep("email");
    setCode("");
    setPendingCode(null);
    setRememberMe(false);
    setError(null);
    setNotice(null);
    setVerifyError(null);
    setOtpStatus("idle");
    setCooldown(0);
    setRequestToken("");
    setVerifyTurnstileToken("");
  };

  return (
    <AuthLayout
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
          {error ?? oauthError ? <FormAlert>{error ?? oauthError}</FormAlert> : null}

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

          <GoogleAuthButton />

          <div>
            <TurnstileWidget
              action="login"
              onVerify={setRequestToken}
              onExpire={clearRequestToken}
              onError={clearRequestToken}
              resetKey={requestResetKey}
            />

            <button
              type="submit"
              className={`${primaryButtonClass} mt-3`}
              disabled={loading || email.trim() === "" || !requestToken}
            >
              {loading ? <Loader2 className="size-4 animate-spin" /> : <Mail className="size-4" />}
              Enviar código
              {loading ? null : <ArrowRight className="size-4" />}
            </button>
          </div>

          <p className="text-center text-sm text-zinc-500">
            ¿No tienes cuenta?{" "}
            <Link to="/register" className="font-medium text-zinc-900 hover:underline">
              Regístrate
            </Link>
          </p>
        </form>
      ) : (
        <div>
          {error ? (
            <div className="mb-5">
              <FormAlert>{error}</FormAlert>
            </div>
          ) : null}
          {notice && !error ? (
            <div className="mb-5">
              <FormAlert tone="success">{notice}</FormAlert>
            </div>
          ) : null}

          <OtpInput
            value={code}
            onChange={handleCodeChange}
            onComplete={handleOtpComplete}
            status={otpStatus}
            autoFocus
          />

          <label className="mt-5 flex items-center justify-center gap-2.5 text-sm text-zinc-600">
            <input
              type="checkbox"
              checked={rememberMe}
              onChange={(event) => setRememberMe(event.target.checked)}
              disabled={verifyBusy}
              className="size-4 rounded border-zinc-300 accent-green-600 disabled:cursor-not-allowed"
            />
            Recordarme en este dispositivo
          </label>

          <div className="mt-3">
            <TurnstileWidget
              action="login_verify"
              onVerify={setVerifyTurnstileToken}
              onExpire={clearVerifyTurnstile}
              onError={clearVerifyTurnstile}
              resetKey={verifyResetKey}
            />
          </div>

          {/* Sin altura reservada: solo ocupa espacio cuando hay un mensaje de estado. */}
          <div
            className={`text-center text-sm ${hasStatus ? "mt-3" : ""}`}
            aria-live="polite"
          >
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
            {awaitingTurnstile ? (
              <span className="inline-flex items-center gap-2 font-medium text-zinc-500">
                <Loader2 className="size-4 animate-spin text-zinc-400" />
                Completando verificación de seguridad...
              </span>
            ) : null}
          </div>

          <div className="mt-3 flex flex-col items-center gap-2 text-sm">
            <button
              type="button"
              onClick={handleResend}
              disabled={loading || cooldown > 0 || !verifyTurnstileToken || verifyBusy}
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
