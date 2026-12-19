import { useEffect, useRef } from "react";
import type {
  AnimationEvent as ReactAnimationEvent,
  ChangeEvent,
  ClipboardEvent,
  CSSProperties,
  FocusEvent,
  KeyboardEvent,
} from "react";

const LENGTH = 6;

export type OtpStatus = "idle" | "verifying" | "success" | "error";

interface OtpInputProps {
  value: string;
  onChange: (value: string) => void;
  /** Se dispara una sola vez cuando las 6 casillas quedan completas (tecleando o pegando). */
  onComplete?: (code: string) => void;
  status?: OtpStatus;
  disabled?: boolean;
  autoFocus?: boolean;
}

const baseInputClass =
  "h-12 w-11 sm:h-13 sm:w-12 rounded-xl border text-center text-lg font-semibold transition-all duration-200 focus:outline-none";

const statusInputClass: Record<OtpStatus, string> = {
  idle: "border-zinc-200 bg-white text-zinc-900 focus:border-green-600 focus:ring-2 focus:ring-green-600/15",
  verifying: "border-zinc-300 bg-zinc-50 text-zinc-500 cursor-wait",
  success: "border-green-600 bg-green-50/70 text-green-700 ring-2 ring-green-600/20 animate-otp-hop",
  error: "border-red-500 bg-red-50/70 text-red-700 ring-2 ring-red-500/20",
};

export function OtpInput({
  value,
  onChange,
  onComplete,
  status = "idle",
  disabled = false,
  autoFocus = false,
}: OtpInputProps) {
  const inputsRef = useRef<Array<HTMLInputElement | null>>([]);
  const digits = value.replace(/\D/g, "").slice(0, LENGTH);
  // Fuente de verdad síncrona: el foco y el auto-envío ocurren antes de que React re-renderice.
  const digitsRef = useRef(digits);
  digitsRef.current = digits;
  const statusRef = useRef(status);
  statusRef.current = status;
  const onCompleteRef = useRef(onComplete);
  onCompleteRef.current = onComplete;
  const interactedDuringErrorRef = useRef(false);

  const locked = disabled || status === "verifying" || status === "success";

  useEffect(() => {
    if (autoFocus) inputsRef.current[0]?.focus();
  }, [autoFocus]);

  // Al verificar o celebrar el éxito se quita el foco para no arrastrar la selección azul del navegador.
  useEffect(() => {
    if (status !== "verifying" && status !== "success") return;
    const active = document.activeElement;
    if (active instanceof HTMLInputElement && inputsRef.current.includes(active)) {
      active.blur();
    }
  }, [status]);

  // Mientras dura la sacudida de error, registra cualquier interacción del usuario para no robarle el foco.
  useEffect(() => {
    if (status !== "error") return;
    interactedDuringErrorRef.current = false;
    const markInteraction = () => {
      interactedDuringErrorRef.current = true;
    };
    document.addEventListener("pointerdown", markInteraction, true);
    return () => {
      document.removeEventListener("pointerdown", markInteraction, true);
    };
  }, [status]);

  const handleShakeEnd = (event: ReactAnimationEvent<HTMLDivElement>) => {
    if (event.animationName !== "otp-shake" || event.target !== event.currentTarget) return;
    if (statusRef.current !== "error" || digitsRef.current !== "") return;
    if (interactedDuringErrorRef.current) return;
    const active = document.activeElement;
    if (active && active !== document.body && active !== document.documentElement) return;
    const first = inputsRef.current[0];
    if (!first || first.disabled) return;
    first.focus();
    first.select();
  };

  const focusAt = (index: number) => {
    const target = inputsRef.current[Math.max(0, Math.min(LENGTH - 1, index))];
    target?.focus();
    target?.select();
  };

  const commit = (rawNext: string, focusIndex: number) => {
    const next = rawNext.replace(/\D/g, "").slice(0, LENGTH);
    digitsRef.current = next;
    onChange(next);

    // Al completar los 6 dígitos no se re-selecciona la última casilla para evitar el resaltado azul.
    const isComplete = next.length === LENGTH;
    if (!isComplete) {
      focusAt(focusIndex);
    }

    const currentStatus = statusRef.current;
    if (
      isComplete &&
      onCompleteRef.current &&
      currentStatus !== "verifying" &&
      currentStatus !== "success"
    ) {
      onCompleteRef.current(next);
    }
  };

  const handleChange = (index: number, event: ChangeEvent<HTMLInputElement>) => {
    const incoming = event.target.value.replace(/\D/g, "");
    const current = digitsRef.current;
    if (!incoming) {
      commit(current.slice(0, index) + current.slice(index + 1), index);
      return;
    }
    const next = current.slice(0, index) + incoming + current.slice(index + 1);
    commit(next, incoming.length > 1 ? Math.min(next.length, LENGTH - 1) : index + 1);
  };

  const handleKeyDown = (index: number, event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Backspace") {
      event.preventDefault();
      const current = digitsRef.current;
      if (current[index]) {
        commit(current.slice(0, index) + current.slice(index + 1), index);
      } else if (index > 0) {
        commit(current.slice(0, index - 1), index - 1);
      }
      return;
    }
    if (event.key === "ArrowLeft") {
      event.preventDefault();
      focusAt(index - 1);
    } else if (event.key === "ArrowRight") {
      event.preventDefault();
      focusAt(index + 1);
    }
  };

  const handlePaste = (index: number, event: ClipboardEvent<HTMLInputElement>) => {
    event.preventDefault();
    const pasted = event.clipboardData.getData("text").replace(/\D/g, "").slice(0, LENGTH);
    if (!pasted) return;
    const current = digitsRef.current;
    const start = pasted.length >= LENGTH ? 0 : Math.min(index, current.length);
    const next = current.slice(0, start) + pasted;
    commit(next, Math.min(next.length, LENGTH - 1));
  };

  const handleFocus = (index: number, event: FocusEvent<HTMLInputElement>) => {
    if (index > digitsRef.current.length) {
      focusAt(digitsRef.current.length);
      return;
    }
    event.currentTarget.select();
  };

  return (
    <div
      role="group"
      aria-label="Código de verificación de 6 dígitos"
      className={`flex items-center justify-center gap-2 sm:gap-2.5 ${
        status === "error" ? "animate-otp-shake" : ""
      }`}
      onAnimationEnd={handleShakeEnd}
    >
      {Array.from({ length: LENGTH }, (_, index) => (
        <input
          key={index}
          ref={(element) => {
            inputsRef.current[index] = element;
          }}
          value={digits[index] ?? ""}
          onChange={(event) => handleChange(index, event)}
          onKeyDown={(event) => handleKeyDown(index, event)}
          onPaste={(event) => handlePaste(index, event)}
          onFocus={(event) => handleFocus(index, event)}
          type="text"
          inputMode="numeric"
          pattern="[0-9]*"
          autoComplete={index === 0 ? "one-time-code" : "off"}
          maxLength={1}
          disabled={locked}
          aria-label={`Dígito ${index + 1} de ${LENGTH}`}
          aria-invalid={status === "error"}
          style={status === "success" ? ({ "--stagger-index": index } as CSSProperties) : undefined}
          className={`${baseInputClass} ${statusInputClass[status]}`}
        />
      ))}
    </div>
  );
}
